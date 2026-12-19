package sms

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PGXRepository is the SQL of the D07 outbox: the request side and the worker.
type PGXRepository struct {
	db *pgxpool.Pool
}

// NewPGXRepository returns a PGXRepository on the given pool. It panics on a nil pool (D03).
func NewPGXRepository(db *pgxpool.Pool) *PGXRepository {
	if db == nil {
		panic("sms: NewPGXRepository: db is nil")
	}
	return &PGXRepository{db: db}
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
func (s *PGXRepository) claimNext(ctx context.Context, now time.Time) (claimedRecipient, error) {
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
func (s *PGXRepository) markSent(ctx context.Context, id uuid.UUID, now time.Time, provider, providerMsgID string) error {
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
func (s *PGXRepository) markRetry(ctx context.Context, id uuid.UUID, next time.Time, reason string) error {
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
func (s *PGXRepository) markFailed(ctx context.Context, id uuid.UUID, reason string) error {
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
func (s *PGXRepository) failStale(ctx context.Context, cutoff time.Time) (int, error) {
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

// resolvedRecipient is one number to send to. GroupID is nil for a contact named directly.
type resolvedRecipient struct {
	ContactID uuid.UUID
	GroupID   *uuid.UUID
	Number    string
}

// resolved is the result of resolve. Not-found IDs keep the order of the request.
type resolved struct {
	Recipients         []resolvedRecipient
	NotFoundContactIDs []uuid.UUID
	NotFoundGroupIDs   []uuid.UUID
}

// newRecipient is a recipient to save. Status is 'pending' or 'failed';
// ErrorMessage is only set for 'failed'.
type newRecipient struct {
	ContactID    uuid.UUID
	GroupID      *uuid.UUID
	Number       string
	Status       string
	ErrorMessage string
}

// newMessage is a message to save with all its recipients.
type newMessage struct {
	SenderID   uuid.UUID
	Body       string
	Recipients []newRecipient
}

// recipientView has no number and no body: personal data stays out of status polling.
type recipientView struct {
	ContactID    *uuid.UUID
	Status       string
	Attempts     int
	SentAt       *time.Time
	ErrorMessage *string
}

// messageView is a message with its derived status (design §8) and recipients.
type messageView struct {
	ID         uuid.UUID
	SenderID   uuid.UUID
	Status     string
	CreatedAt  time.Time
	Recipients []recipientView
}

const pgForeignKeyViolation = "23503"

func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == pgForeignKeyViolation
}

// senderNumber returns the sender's phone number. Returns errNotFound for an unknown sender.
func (s *PGXRepository) senderNumber(ctx context.Context, senderID uuid.UUID) (string, error) {
	const query = `SELECT phonenumber FROM senders WHERE id = $1`

	var number string
	err := s.db.QueryRow(ctx, query,
		senderID, //$1
	).Scan(&number)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", fmt.Errorf("senderNumber: %w", errNotFound)
		}
		return "", fmt.Errorf("senderNumber: %w", err)
	}

	return number, nil
}

// resolve turns contact and group IDs into numbers. It does not remove duplicates.
// A group without members is found, it just adds no recipients.
func (s *PGXRepository) resolve(ctx context.Context, contactIDs, groupIDs []uuid.UUID) (resolved, error) {
	res := resolved{
		Recipients:         []resolvedRecipient{},
		NotFoundContactIDs: []uuid.UUID{},
		NotFoundGroupIDs:   []uuid.UUID{},
	}

	if len(contactIDs) > 0 {
		const query = `SELECT id, number FROM contacts WHERE id = ANY($1)`

		rows, err := s.db.Query(ctx, query,
			contactIDs, //$1
		)
		if err != nil {
			return resolved{}, fmt.Errorf("resolve: contacts: %w", err)
		}
		found := make(map[uuid.UUID]bool, len(contactIDs))
		for rows.Next() {
			var r resolvedRecipient
			if err := rows.Scan(&r.ContactID, &r.Number); err != nil {
				rows.Close()
				return resolved{}, fmt.Errorf("resolve: scan contact: %w", err)
			}
			found[r.ContactID] = true
			res.Recipients = append(res.Recipients, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return resolved{}, fmt.Errorf("resolve: contacts rows: %w", err)
		}
		for _, id := range contactIDs {
			if !found[id] {
				res.NotFoundContactIDs = append(res.NotFoundContactIDs, id)
			}
		}
	}

	if len(groupIDs) > 0 {
		const groupsQuery = `SELECT id FROM contact_groups WHERE id = ANY($1)`

		rows, err := s.db.Query(ctx, groupsQuery,
			groupIDs, //$1
		)
		if err != nil {
			return resolved{}, fmt.Errorf("resolve: groups: %w", err)
		}
		found := make(map[uuid.UUID]bool, len(groupIDs))
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return resolved{}, fmt.Errorf("resolve: scan group: %w", err)
			}
			found[id] = true
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return resolved{}, fmt.Errorf("resolve: groups rows: %w", err)
		}
		for _, id := range groupIDs {
			if !found[id] {
				res.NotFoundGroupIDs = append(res.NotFoundGroupIDs, id)
			}
		}

		const membersQuery = `
			SELECT cgm.group_id, c.id, c.number
			FROM contact_group_members cgm
			JOIN contacts c ON c.id = cgm.contact_id
			WHERE cgm.group_id = ANY($1)`

		mrows, err := s.db.Query(ctx, membersQuery,
			groupIDs, //$1
		)
		if err != nil {
			return resolved{}, fmt.Errorf("resolve: members: %w", err)
		}
		for mrows.Next() {
			var r resolvedRecipient
			var groupID uuid.UUID
			if err := mrows.Scan(&groupID, &r.ContactID, &r.Number); err != nil {
				mrows.Close()
				return resolved{}, fmt.Errorf("resolve: scan member: %w", err)
			}
			r.GroupID = &groupID
			res.Recipients = append(res.Recipients, r)
		}
		mrows.Close()
		if err := mrows.Err(); err != nil {
			return resolved{}, fmt.Errorf("resolve: members rows: %w", err)
		}
	}

	return res, nil
}

// createMessage saves the message and all its recipients in one transaction.
// now is the caller's clock, used for created_at and next_attempt_at. A missing
// sender returns errForeignKey and nothing is saved.
func (s *PGXRepository) createMessage(ctx context.Context, m newMessage, now time.Time) (_ uuid.UUID, retErr error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return uuid.Nil, fmt.Errorf("createMessage: begin: %w", err)
	}
	defer func() {
		// After Commit, Rollback returns ErrTxClosed. That is expected.
		if err := tx.Rollback(ctx); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
			retErr = errors.Join(retErr, fmt.Errorf("createMessage: rollback: %w", err))
		}
	}()

	// messages.status is left to its column default until the column is dropped.
	const messageQuery = `
		INSERT INTO messages (sender_id, body, created_at)
		VALUES ($1, $2, $3)
		RETURNING id`

	var id uuid.UUID
	err = tx.QueryRow(ctx, messageQuery,
		m.SenderID, //$1
		m.Body,     //$2
		now,        //$3
	).Scan(&id)
	if err != nil {
		if isForeignKeyViolation(err) {
			return uuid.Nil, fmt.Errorf("createMessage: insert message: %w", errForeignKey)
		}
		return uuid.Nil, fmt.Errorf("createMessage: insert message: %w", err)
	}

	if len(m.Recipients) > 0 {
		const recipientQuery = `
			INSERT INTO message_recipients
				(message_id, group_id, contact_id, phone_number, status, error_message, next_attempt_at, created_at)
			VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), $7, $8)`

		batch := &pgx.Batch{}
		for _, r := range m.Recipients {
			batch.Queue(recipientQuery,
				id,             //$1
				r.GroupID,      //$2 nil becomes NULL
				r.ContactID,    //$3
				r.Number,       //$4
				r.Status,       //$5
				r.ErrorMessage, //$6
				now,            //$7
				now,            //$8
			)
		}

		results := tx.SendBatch(ctx, batch)
		for range m.Recipients {
			if _, err := results.Exec(); err != nil {
				if closeErr := results.Close(); closeErr != nil {
					err = errors.Join(err, closeErr)
				}
				if isForeignKeyViolation(err) {
					return uuid.Nil, fmt.Errorf("createMessage: insert recipient: %w", errForeignKey)
				}
				return uuid.Nil, fmt.Errorf("createMessage: insert recipient: %w", err)
			}
		}
		if err := results.Close(); err != nil {
			return uuid.Nil, fmt.Errorf("createMessage: close batch: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return uuid.Nil, fmt.Errorf("createMessage: commit: %w", err)
	}

	return id, nil
}

// getMessage reads a message with its recipients and derived status (design §8).
// Returns errNotFound for an unknown message. Recipient order is stable between
// polls but not insertion order: createMessage gives every recipient the same
// created_at, so the id decides.
func (s *PGXRepository) getMessage(ctx context.Context, id uuid.UUID) (messageView, error) {
	const messageQuery = `SELECT id, sender_id, created_at FROM messages WHERE id = $1`

	var v messageView
	err := s.db.QueryRow(ctx, messageQuery,
		id, //$1
	).Scan(&v.ID, &v.SenderID, &v.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return messageView{}, fmt.Errorf("getMessage: %w", errNotFound)
		}
		return messageView{}, fmt.Errorf("getMessage: %w", err)
	}

	const recipientsQuery = `
		SELECT contact_id, status, attempts, sent_at, error_message
		FROM message_recipients
		WHERE message_id = $1
		ORDER BY created_at, id`

	rows, err := s.db.Query(ctx, recipientsQuery,
		id, //$1
	)
	if err != nil {
		return messageView{}, fmt.Errorf("getMessage: recipients: %w", err)
	}
	defer rows.Close()

	v.Recipients = []recipientView{}
	for rows.Next() {
		var r recipientView
		if err := rows.Scan(&r.ContactID, &r.Status, &r.Attempts, &r.SentAt, &r.ErrorMessage); err != nil {
			return messageView{}, fmt.Errorf("getMessage: scan recipient: %w", err)
		}
		v.Recipients = append(v.Recipients, r)
	}
	if err := rows.Err(); err != nil {
		return messageView{}, fmt.Errorf("getMessage: recipients rows: %w", err)
	}

	statuses := make([]string, len(v.Recipients))
	for i, r := range v.Recipients {
		statuses[i] = r.Status
	}
	v.Status = deriveStatus(statuses)

	return v, nil
}

// deriveStatus is the message status from its recipients' statuses (design §8).
func deriveStatus(statuses []string) string {
	if len(statuses) == 0 {
		return "failed"
	}
	sent := 0
	for _, st := range statuses {
		switch st {
		case "pending", "sending":
			return "pending"
		case "sent":
			sent++
		}
	}
	switch sent {
	case len(statuses):
		return "sent"
	case 0:
		return "failed"
	default:
		return "partial"
	}
}
