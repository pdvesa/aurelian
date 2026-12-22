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

// NOTE i think provider name should be not null in migrations, maybe add other constraints
// force updates with failure to have error non NULL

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
	resolve(ctx context.Context, contactIDs, groupIDs []uuid.UUID, limit int) (resolved, error)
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

// Recipient and message statuses; the SQL keeps literals so the partial indexes match.
const (
	statusPending = "pending"
	statusSending = "sending"
	statusSent    = "sent"
	statusFailed  = "failed"
	statusPartial = "partial"
)

// staleReason is what failStale writes; markSent may still record a success on such a row (design §8).
// markSent matches the exact text: changing it strands rows already failed with the old one.
const staleReason = "outcome unknown: claim expired"

const pgForeignKeyViolation = "23503"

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

// resolvedRecipient is one contact and the number to send to.
type resolvedRecipient struct {
	ContactID uuid.UUID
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

func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == pgForeignKeyViolation
}

// Worker side (design §7, §8).

// claimNext takes one due recipient and marks it 'sending'. Returns errNotFound
// when nothing is due.
func (repo *PGXRepository) claimNext(ctx context.Context, now time.Time) (claimedRecipient, error) {
	if now.IsZero() {
		return claimedRecipient{}, fmt.Errorf("claimNext: %w", errInvalidInput)
	}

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
	// The provider name is gateway.Name(), so an empty one is a bug.
	if now.IsZero() || provider == "" {
		return fmt.Errorf("markSent: %w", errInvalidInput)
	}

	// Only a row still 'sending' changes, except a row failStale failed meanwhile: the
	// send did happen, so the late success is recorded (it can't cause a resend).
	// markRetry and markFailed stay strict.
	// An empty provider message ID is stored as NULL: the SMS did go out, and refusing it
	// would later show it as "claim expired".
	const query = `
		UPDATE message_recipients
		SET status = 'sent',
			sent_at = $2,
			provider_name = $3,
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
// careful with next calc, longer than cutoff will break
func (repo *PGXRepository) markRetry(ctx context.Context, id uuid.UUID, next time.Time, reason string) error {
	if next.IsZero() || reason == "" {
		return fmt.Errorf("markRetry: %w", errInvalidInput)
	}

	const query = `
		UPDATE message_recipients
		SET status = 'pending',
			next_attempt_at = $2,
			error_message = $3,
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
	if reason == "" {
		return fmt.Errorf("markFailed: %w", errInvalidInput)
	}

	const query = `
		UPDATE message_recipients
		SET status = 'failed',
			error_message = $2,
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
// careful with the cutoff calc, has to be longer that max send timeout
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
	const query = `
		SELECT phonenumber
		FROM senders
		WHERE id = $1`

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

// resolve turns contact and group IDs into numbers, each contact once. More than
// limit contacts returns errTooMany. A group without members is found, it just adds
// no recipients.
// Recipients can be empty for valid input (every ID unknown, or only empty groups): the caller must check.
func (repo *PGXRepository) resolve(ctx context.Context, contactIDs, groupIDs []uuid.UUID, limit int) (resolved, error) {
	const groupsQuery = `
		SELECT id
		FROM contact_groups
		WHERE id = ANY($1)`

	const contactsQuery = `
		SELECT id
		FROM contacts
		WHERE id = ANY($1)`

	// UNION keeps each contact once, however many ways it was named.
	const recipientsQuery = `
		SELECT id, number FROM contacts WHERE id = ANY($1)
		UNION
		SELECT c.id, c.number
		FROM contact_group_members m
		JOIN contacts c ON c.id = m.contact_id
		WHERE m.group_id = ANY($2)
		LIMIT $3`

	var res resolved
	// One snapshot for all three queries, so a group deleted between them can't be
	// reported as found but empty.
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err := pgx.BeginTxFunc(ctx, repo.db, opts, func(tx pgx.Tx) error {
		var foundGroups, foundContacts []uuid.UUID
		var err error

		if len(groupIDs) > 0 {
			foundGroups, err = queryIDs(ctx, tx, groupsQuery, groupIDs)
			if err != nil {
				return fmt.Errorf("groups: %w", err)
			}
		}

		if len(contactIDs) > 0 {
			foundContacts, err = queryIDs(ctx, tx, contactsQuery, contactIDs)
			if err != nil {
				return fmt.Errorf("contacts: %w", err)
			}
		}

		rows, err := tx.Query(ctx,
			recipientsQuery,
			contactIDs, //$1
			groupIDs,   //$2
			limit+1,    //$3 one extra row shows there are more than limit
		)
		if err != nil {
			return fmt.Errorf("recipients: %w", err)
		}
		defer rows.Close()

		res.Recipients = make([]resolvedRecipient, 0)
		for rows.Next() {
			var r resolvedRecipient
			err = rows.Scan(
				&r.ContactID,
				&r.Number,
			)
			if err != nil {
				return fmt.Errorf("scan recipient: %w", err)
			}
			res.Recipients = append(res.Recipients, r)
		}
		err = rows.Err()
		if err != nil {
			return fmt.Errorf("recipients rows: %w", err)
		}

		if len(res.Recipients) > limit {
			return errTooMany
		}

		res.NotFoundContactIDs = missing(contactIDs, foundContacts)
		res.NotFoundGroupIDs = missing(groupIDs, foundGroups)

		return nil
	})
	if err != nil {
		return resolved{}, fmt.Errorf("resolve: %w", err)
	}

	return res, nil
}

// queryIDs runs a query that takes a list of IDs and returns one ID per row.
func queryIDs(ctx context.Context, tx pgx.Tx, query string, ids []uuid.UUID) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx,
		query,
		ids, //$1
	)
	if err != nil {
		return nil, fmt.Errorf("queryIDs: %w", err)
	}
	defer rows.Close()

	found := make([]uuid.UUID, 0, len(ids))
	for rows.Next() {
		var id uuid.UUID
		err = rows.Scan(
			&id,
		)
		if err != nil {
			return nil, fmt.Errorf("queryIDs: scan: %w", err)
		}
		found = append(found, id)
	}
	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("queryIDs: rows: %w", err)
	}

	return found, nil
}

// missing returns the requested IDs that are not in found, in request order, each
// once. Never nil.
func missing(requested, found []uuid.UUID) []uuid.UUID {
	seen := make(map[uuid.UUID]bool, len(requested))
	for _, id := range found {
		seen[id] = true
	}

	notFound := make([]uuid.UUID, 0)
	for _, id := range requested {
		if !seen[id] {
			notFound = append(notFound, id)
			seen[id] = true
		}
	}

	return notFound
}

// createMessage saves the message and all its recipients in one transaction.
// now is the caller's clock, used for created_at and next_attempt_at. A missing
// sender returns errForeignKey and nothing is saved. Input that checkNewMessage
// rejects is a caller bug: it returns an error and saves nothing.
// timeout can report failure after saving (=possible double message)
func (repo *PGXRepository) createMessage(ctx context.Context, m newMessage, now time.Time) (uuid.UUID, error) {
	err := checkNewMessage(m, now)
	if err != nil {
		return uuid.Nil, fmt.Errorf("createMessage: %w: %w", errInvalidInput, err)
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

		const recipientQuery = `
			INSERT INTO message_recipients
				(message_id, contact_id, phone_number, status, error_message, next_attempt_at, created_at)
			VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, $7)`

		batch := &pgx.Batch{}
		for _, r := range m.Recipients {
			batch.Queue(recipientQuery,
				id,             //$1
				r.ContactID,    //$2
				r.Number,       //$3
				r.Status,       //$4
				r.ErrorMessage, //$5
				now,            //$6
				now,            //$7
			)
		}

		// Close runs every queued Exec and returns the first error.
		err = tx.SendBatch(ctx, batch).Close()
		if err != nil {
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

	// The service deduplicates sendable recipients by phone (design §2 step 5), a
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
			if r.ErrorMessage != "" {
				return fmt.Errorf("recipient %d: pending with an error message", i)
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

	// A message with only failed recipients would be stored and never sent (design §2 step 6).
	if len(pending) == 0 {
		return errors.New("no pending recipient")
	}

	return nil
}

// getMessage reads a message with its recipients.
// Returns errNotFound for an unknown message. Recipient order is stable between
// polls but not insertion order: createMessage gives every recipient the same
// created_at, so the id decides.
func (repo *PGXRepository) getMessage(ctx context.Context, id uuid.UUID) (messageView, error) {
	const messageQuery = `
		SELECT id, sender_id, created_at
		FROM messages
		WHERE id = $1`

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

	v.Recipients = make([]recipientView, 0)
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
	err = rows.Err()
	if err != nil {
		return messageView{}, fmt.Errorf("getMessage: recipients rows: %w", err)
	}

	return v, nil
}
