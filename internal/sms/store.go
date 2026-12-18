package sms

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store is the SQL the SMS worker needs (D07).
type Store struct {
	db *pgxpool.Pool
}

// NewStore returns a Store on the given pool. It panics on a nil pool (D03).
func NewStore(db *pgxpool.Pool) *Store {
	if db == nil {
		panic("sms: NewStore: db is nil")
	}
	return &Store{db: db}
}

// claimedRecipient is one recipient taken by the worker. To is the recipient's
// number, From the sender's.
type claimedRecipient struct {
	ID        uuid.UUID
	MessageID uuid.UUID
	To        string
	From      string
	Body      string
	Attempts  int
}

// claimNext takes one due recipient and marks it 'sending'. Returns errNotFound
// when nothing is due.
func (s *Store) claimNext(ctx context.Context, now time.Time) (claimedRecipient, error) {
	// 'pending' stays a literal so Postgres can use the partial index with a generic plan.
	const query = `
		WITH due AS (
			SELECT id FROM message_recipients
			WHERE status = 'pending' AND next_attempt_at <= $1
			ORDER BY next_attempt_at
			LIMIT 1
			FOR UPDATE SKIP LOCKED
		)
		UPDATE message_recipients r
		SET status = 'sending',
			claimed_at = $1,
			attempts = r.attempts + 1
		FROM due, messages m, senders s
		WHERE r.id = due.id AND m.id = r.message_id AND s.id = m.sender_id
		RETURNING r.id, r.message_id, r.phone_number, s.phonenumber, m.body, r.attempts`

	var c claimedRecipient
	err := s.db.QueryRow(ctx, query,
		now, //$1
	).Scan(
		&c.ID,
		&c.MessageID,
		&c.To,
		&c.From,
		&c.Body,
		&c.Attempts,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return claimedRecipient{}, fmt.Errorf("claimNext: %w", errNotFound)
		}
		return claimedRecipient{}, fmt.Errorf("claimNext: %w", err)
	}

	return c, nil
}

// markSent records a successful send.
func (s *Store) markSent(ctx context.Context, id uuid.UUID, now time.Time, provider, providerMsgID string) error {
	// Like markRetry and markFailed: only a row still 'sending' changes. A slow send
	// may have been failed by failStale meanwhile, and its late result must not overwrite that.
	const query = `
		UPDATE message_recipients
		SET status = 'sent',
			sent_at = $2,
			provider_name = NULLIF($3, ''),
			provider_message_id = NULLIF($4, ''),
			error_message = NULL,
			claimed_at = NULL
		WHERE id = $1 AND status = 'sending'`

	ct, err := s.db.Exec(ctx, query,
		id,            //$1
		now,           //$2
		provider,      //$3
		providerMsgID, //$4
	)
	if err != nil {
		return fmt.Errorf("markSent: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return fmt.Errorf("markSent: %w", errNotFound)
	}

	return nil
}

// markRetry puts the recipient back to 'pending' for another attempt at next.
func (s *Store) markRetry(ctx context.Context, id uuid.UUID, next time.Time, reason string) error {
	const query = `
		UPDATE message_recipients
		SET status = 'pending',
			next_attempt_at = $2,
			error_message = NULLIF($3, ''),
			claimed_at = NULL
		WHERE id = $1 AND status = 'sending'`

	ct, err := s.db.Exec(ctx, query,
		id,     //$1
		next,   //$2
		reason, //$3
	)
	if err != nil {
		return fmt.Errorf("markRetry: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return fmt.Errorf("markRetry: %w", errNotFound)
	}

	return nil
}

// markFailed gives up on the recipient.
func (s *Store) markFailed(ctx context.Context, id uuid.UUID, reason string) error {
	const query = `
		UPDATE message_recipients
		SET status = 'failed',
			error_message = NULLIF($2, ''),
			claimed_at = NULL
		WHERE id = $1 AND status = 'sending'`

	ct, err := s.db.Exec(ctx, query,
		id,     //$1
		reason, //$2
	)
	if err != nil {
		return fmt.Errorf("markFailed: %w", err)
	}
	if ct.RowsAffected() == 0 {
		return fmt.Errorf("markFailed: %w", errNotFound)
	}

	return nil
}

// failStale fails recipients claimed before cutoff (the worker died mid-send, so
// the outcome is unknown). Returns how many rows changed.
func (s *Store) failStale(ctx context.Context, cutoff time.Time) (int, error) {
	const query = `
		UPDATE message_recipients
		SET status = 'failed',
			error_message = 'outcome unknown: claim expired',
			claimed_at = NULL
		WHERE status = 'sending' AND claimed_at < $1`

	ct, err := s.db.Exec(ctx, query,
		cutoff, //$1
	)
	if err != nil {
		return 0, fmt.Errorf("failStale: %w", err)
	}

	return int(ct.RowsAffected()), nil
}
