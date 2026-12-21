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

// workerStore is what the worker may do: claim and record results, never create or read messages (D07 design §5).
type workerStore interface {
	claimNext(ctx context.Context, now time.Time) (claimedRecipient, error)
	markSent(ctx context.Context, id uuid.UUID, now time.Time, provider, providerMsgID string) error
	markRetry(ctx context.Context, id uuid.UUID, next time.Time, reason string) error
	markFailed(ctx context.Context, id uuid.UUID, reason string) error
	failStale(ctx context.Context, cutoff time.Time) (int, error)
}

// recipientResolver is what the send service uses to turn IDs into numbers (D07 design §2).
type recipientResolver interface {
	senderNumber(ctx context.Context, senderID uuid.UUID) (string, error)
	resolve(ctx context.Context, contactIDs, groupIDs []uuid.UUID) (resolved, error)
}

// outboxStore is what the send service uses to save and read messages (D07 design §2, §3).
type outboxStore interface {
	createMessage(ctx context.Context, m newMessage, now time.Time) (uuid.UUID, error)
	getMessage(ctx context.Context, id uuid.UUID) (messageView, error)
}

var (
	_ workerStore       = (*PGXRepository)(nil)
	_ recipientResolver = (*PGXRepository)(nil)
	_ outboxStore       = (*PGXRepository)(nil)
)

// PGXRepository implements all three: the SQL of the D07 outbox.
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

// resolvedRecipient is one number to send to. GroupID is uuid.Nil for a contact named directly.
type resolvedRecipient struct {
	ContactID uuid.UUID
	GroupID   uuid.UUID
	Number    string
}

// resolved is the result of resolve. Not-found IDs keep the order of the request.
type resolved struct {
	Recipients         []resolvedRecipient
	NotFoundContactIDs []uuid.UUID
	NotFoundGroupIDs   []uuid.UUID
}

// newRecipient is a recipient to save. GroupID is uuid.Nil for a contact named
// directly. Status is 'pending' or 'failed'; ErrorMessage is only set for 'failed'.
type newRecipient struct {
	ContactID    uuid.UUID
	GroupID      uuid.UUID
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
// A NULL contact_id reads as uuid.Nil and a NULL error_message as "". SentAt is the
// only pointer because a NULL timestamp has no clean zero value (nil = not sent yet).
type recipientView struct {
	ContactID    uuid.UUID
	Status       string
	Attempts     int
	SentAt       *time.Time
	ErrorMessage string
}

// messageView is a message with its recipients. The repository returns what it
// read; the service derives the status from these rows (design §8).
type messageView struct {
	ID         uuid.UUID
	SenderID   uuid.UUID
	CreatedAt  time.Time
	Recipients []recipientView
}

// staleReason is what failStale writes; markSent may still record a success on such a row (design §8).
// markSent matches the exact text: changing it strands rows already failed with the old one.
const staleReason = "outcome unknown: claim expired"

const pgForeignKeyViolation = "23503"

func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == pgForeignKeyViolation
}

// Worker side (design §7, §8).

// claimNext takes one due recipient and marks it 'sending'. Returns errNotFound
// when nothing is due.
func (repo *PGXRepository) claimNext(ctx context.Context, now time.Time) (claimedRecipient, error) {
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
	err := repo.db.QueryRow(ctx,
		query,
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
func (repo *PGXRepository) markSent(ctx context.Context, id uuid.UUID, now time.Time, provider, providerMsgID string) error {
	// Only a row still 'sending' changes, except a row failStale failed meanwhile: the
	// send did happen, so the late success is recorded (it can't cause a resend).
	// markRetry and markFailed stay strict.
	const query = `
		UPDATE message_recipients
		SET status = 'sent',
			sent_at = $2,
			provider_name = NULLIF($3, ''),
			provider_message_id = NULLIF($4, ''),
			error_message = NULL,
			claimed_at = NULL
		WHERE id = $1 AND (status = 'sending' OR (status = 'failed' AND error_message = $5))`

	ct, err := repo.db.Exec(ctx,
		query,
		id,            //$1
		now,           //$2
		provider,      //$3
		providerMsgID, //$4
		staleReason,   //$5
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
func (repo *PGXRepository) markRetry(ctx context.Context, id uuid.UUID, next time.Time, reason string) error {
	const query = `
		UPDATE message_recipients
		SET status = 'pending',
			next_attempt_at = $2,
			error_message = NULLIF($3, ''),
			claimed_at = NULL
		WHERE id = $1 AND status = 'sending'`

	ct, err := repo.db.Exec(ctx,
		query,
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
func (repo *PGXRepository) markFailed(ctx context.Context, id uuid.UUID, reason string) error {
	const query = `
		UPDATE message_recipients
		SET status = 'failed',
			error_message = NULLIF($2, ''),
			claimed_at = NULL
		WHERE id = $1 AND status = 'sending'`

	ct, err := repo.db.Exec(ctx,
		query,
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
func (repo *PGXRepository) failStale(ctx context.Context, cutoff time.Time) (int, error) {
	const query = `
		UPDATE message_recipients
		SET status = 'failed',
			error_message = $2,
			claimed_at = NULL
		WHERE status = 'sending' AND claimed_at < $1`

	ct, err := repo.db.Exec(ctx,
		query,
		cutoff,      //$1
		staleReason, //$2
	)
	if err != nil {
		return 0, fmt.Errorf("failStale: %w", err)
	}

	return int(ct.RowsAffected()), nil
}

// Request side (design §2, §3).

// senderNumber returns the sender's phone number. Returns errNotFound for an unknown sender.
func (repo *PGXRepository) senderNumber(ctx context.Context, senderID uuid.UUID) (string, error) {
	const query = `SELECT phonenumber FROM senders WHERE id = $1`

	var number string
	err := repo.db.QueryRow(ctx,
		query,
		senderID, //$1
	).Scan(
		&number,
	)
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
// Recipients can be empty for valid input (every ID unknown, or only empty groups): the caller must check.
func (repo *PGXRepository) resolve(ctx context.Context, contactIDs, groupIDs []uuid.UUID) (resolved, error) {
	res := resolved{
		Recipients:         []resolvedRecipient{},
		NotFoundContactIDs: []uuid.UUID{},
		NotFoundGroupIDs:   []uuid.UUID{},
	}

	if len(contactIDs) > 0 {
		found, notFound, err := repo.resolveContacts(ctx, contactIDs)
		if err != nil {
			return resolved{}, fmt.Errorf("resolve: contacts: %w", err)
		}
		res.Recipients = append(res.Recipients, found...)
		res.NotFoundContactIDs = append(res.NotFoundContactIDs, notFound...)
	}

	if len(groupIDs) > 0 {
		notFound, err := repo.resolveGroups(ctx, groupIDs)
		if err != nil {
			return resolved{}, fmt.Errorf("resolve: groups: %w", err)
		}
		res.NotFoundGroupIDs = append(res.NotFoundGroupIDs, notFound...)

		members, err := repo.resolveGroupMembers(ctx, groupIDs)
		if err != nil {
			return resolved{}, fmt.Errorf("resolve: members: %w", err)
		}
		res.Recipients = append(res.Recipients, members...)
	}

	return res, nil
}

// resolveContacts returns the numbers of the contacts that exist and the IDs that
// don't, in request order.
func (repo *PGXRepository) resolveContacts(ctx context.Context, ids []uuid.UUID) (found []resolvedRecipient, notFound []uuid.UUID, err error) {
	const query = `SELECT id, number FROM contacts WHERE id = ANY($1)`

	rows, err := repo.db.Query(ctx,
		query,
		ids, //$1
	)
	if err != nil {
		return nil, nil, fmt.Errorf("resolveContacts: %w", err)
	}
	defer rows.Close()

	seen := make(map[uuid.UUID]bool, len(ids))
	for rows.Next() {
		var r resolvedRecipient
		err = rows.Scan(
			&r.ContactID,
			&r.Number,
		)
		if err != nil {
			return nil, nil, fmt.Errorf("resolveContacts: scan: %w", err)
		}
		seen[r.ContactID] = true
		found = append(found, r)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("resolveContacts: rows: %w", err)
	}

	for _, id := range ids {
		if !seen[id] {
			notFound = append(notFound, id)
		}
	}

	return found, notFound, nil
}

// resolveGroups returns the group IDs that don't exist, in request order.
func (repo *PGXRepository) resolveGroups(ctx context.Context, ids []uuid.UUID) (notFound []uuid.UUID, err error) {
	const query = `SELECT id FROM contact_groups WHERE id = ANY($1)`

	rows, err := repo.db.Query(ctx,
		query,
		ids, //$1
	)
	if err != nil {
		return nil, fmt.Errorf("resolveGroups: %w", err)
	}
	defer rows.Close()

	seen := make(map[uuid.UUID]bool, len(ids))
	for rows.Next() {
		var id uuid.UUID
		err = rows.Scan(
			&id,
		)
		if err != nil {
			return nil, fmt.Errorf("resolveGroups: scan: %w", err)
		}
		seen[id] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("resolveGroups: rows: %w", err)
	}

	for _, id := range ids {
		if !seen[id] {
			notFound = append(notFound, id)
		}
	}

	return notFound, nil
}

// resolveGroupMembers returns one recipient per member of the given groups.
func (repo *PGXRepository) resolveGroupMembers(ctx context.Context, groupIDs []uuid.UUID) ([]resolvedRecipient, error) {
	const query = `
		SELECT cgm.group_id, c.id, c.number
		FROM contact_group_members cgm
		JOIN contacts c ON c.id = cgm.contact_id
		WHERE cgm.group_id = ANY($1)`

	rows, err := repo.db.Query(ctx,
		query,
		groupIDs, //$1
	)
	if err != nil {
		return nil, fmt.Errorf("resolveGroupMembers: %w", err)
	}
	defer rows.Close()

	var members []resolvedRecipient
	for rows.Next() {
		var r resolvedRecipient
		var groupID uuid.UUID
		err = rows.Scan(
			&groupID,
			&r.ContactID,
			&r.Number,
		)
		if err != nil {
			return nil, fmt.Errorf("resolveGroupMembers: scan: %w", err)
		}
		r.GroupID = groupID
		members = append(members, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("resolveGroupMembers: rows: %w", err)
	}

	return members, nil
}

// createMessage saves the message and all its recipients in one transaction.
// now is the caller's clock, used for created_at and next_attempt_at. A missing
// sender returns errForeignKey and nothing is saved. Input that checkNewMessage
// rejects is a caller bug: it returns an error and saves nothing.
func (repo *PGXRepository) createMessage(ctx context.Context, m newMessage, now time.Time) (uuid.UUID, error) {
	err := checkNewMessage(m, now)
	if err != nil {
		return uuid.Nil, fmt.Errorf("createMessage: %w", err)
	}

	var id uuid.UUID
	err = pgx.BeginFunc(ctx, repo.db, func(tx pgx.Tx) error {
		// messages.status is left to its column default until the column is dropped.
		const messageQuery = `
			INSERT INTO messages (sender_id, body, created_at)
			VALUES ($1, $2, $3)
			RETURNING id`

		err := tx.QueryRow(ctx,
			messageQuery,
			m.SenderID, //$1
			m.Body,     //$2
			now,        //$3
		).Scan(
			&id,
		)
		if err != nil {
			if isForeignKeyViolation(err) {
				return fmt.Errorf("insert message: %w", errForeignKey)
			}
			return fmt.Errorf("insert message: %w", err)
		}

		// uuid.Nil must be stored as NULL, not the zero UUID (the legacy path got this wrong).
		const recipientQuery = `
			INSERT INTO message_recipients
				(message_id, group_id, contact_id, phone_number, status, error_message, next_attempt_at, created_at)
			VALUES ($1, NULLIF($2, '00000000-0000-0000-0000-000000000000'::uuid), $3, $4, $5, NULLIF($6, ''), $7, $8)`

		batch := &pgx.Batch{}
		for _, r := range m.Recipients {
			batch.Queue(recipientQuery,
				id,             //$1
				r.GroupID,      //$2 uuid.Nil becomes NULL
				r.ContactID,    //$3
				r.Number,       //$4
				r.Status,       //$5
				r.ErrorMessage, //$6
				now,            //$7
				now,            //$8
			)
		}

		// Close runs every queued Exec and returns the first error.
		if err := tx.SendBatch(ctx, batch).Close(); err != nil {
			return fmt.Errorf("insert recipients: %w", err)
		}

		return nil
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("createMessage: %w", err)
	}

	return id, nil
}

// checkNewMessage rejects input the database would store without complaint but
// that is always a caller bug: the service validates first (D05).
func checkNewMessage(m newMessage, now time.Time) error {
	if now.IsZero() {
		return errors.New("zero time")
	}
	if m.Body == "" {
		return errors.New("empty body")
	}
	if len(m.Recipients) == 0 {
		return errors.New("no recipients")
	}

	// The service deduplicates sendable recipients by phone (design §5 step 5), a
	// duplicate would be sent twice. Failed recipients are never sent, so they may repeat.
	pending := make(map[string]bool, len(m.Recipients))
	for i, r := range m.Recipients {
		if r.ContactID == uuid.Nil {
			return fmt.Errorf("recipient %d: no contact", i)
		}
		switch r.Status {
		case statusPending:
			if r.Number == "" {
				return fmt.Errorf("recipient %d: pending without a number", i)
			}
			if pending[r.Number] {
				return fmt.Errorf("recipient %d: number already pending in this message", i)
			}
			pending[r.Number] = true
		case statusFailed:
			if r.ErrorMessage == "" {
				return fmt.Errorf("recipient %d: failed without an error message", i)
			}
		default:
			return fmt.Errorf("recipient %d: status %q, want pending or failed", i, r.Status)
		}
	}

	return nil
}

// getMessage reads a message with its recipients.
// Returns errNotFound for an unknown message. Recipient order is stable between
// polls but not insertion order: createMessage gives every recipient the same
// created_at, so the id decides.
func (repo *PGXRepository) getMessage(ctx context.Context, id uuid.UUID) (messageView, error) {
	const messageQuery = `SELECT id, sender_id, created_at FROM messages WHERE id = $1`

	var v messageView
	err := repo.db.QueryRow(ctx,
		messageQuery,
		id, //$1
	).Scan(
		&v.ID,
		&v.SenderID,
		&v.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return messageView{}, fmt.Errorf("getMessage: %w", errNotFound)
		}
		return messageView{}, fmt.Errorf("getMessage: %w", err)
	}

	const recipientsQuery = `
		SELECT contact_id, status, attempts, sent_at, COALESCE(error_message, '')
		FROM message_recipients
		WHERE message_id = $1
		ORDER BY created_at, id`

	rows, err := repo.db.Query(ctx,
		recipientsQuery,
		id, //$1
	)
	if err != nil {
		return messageView{}, fmt.Errorf("getMessage: recipients: %w", err)
	}
	defer rows.Close()

	v.Recipients = []recipientView{}
	for rows.Next() {
		var r recipientView
		err = rows.Scan(
			&r.ContactID,
			&r.Status,
			&r.Attempts,
			&r.SentAt,
			&r.ErrorMessage,
		)
		if err != nil {
			return messageView{}, fmt.Errorf("getMessage: scan recipient: %w", err)
		}
		v.Recipients = append(v.Recipients, r)
	}
	if err := rows.Err(); err != nil {
		return messageView{}, fmt.Errorf("getMessage: recipients rows: %w", err)
	}

	return v, nil
}
