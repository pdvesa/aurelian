//go:build integration

// Integration tests inside package sms: an exception to the rule that integration tests
// live in their own package (owner, 2026-12-18). The worker's SQL is in unexported methods,
// and testing it only through the worker or the API would hide races like SKIP LOCKED.
// HTTP tests of the API still go in package sms_test. SOME OF THE TESTS WILL BE CHANGED/MOVED/DELETED!
package sms

// HUMAN NOTE: not properly checked, skimmed thru, worker tests will likely stay, other get tested via exported endpoints

import (
	"aurelian/internal/logging"
	"aurelian/internal/testutil"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	testPool *pgxpool.Pool
	testRepo *PGXRepository
	debug    = flag.Bool("debug", false, "enable debug info")
)

// seedSenderID is the sender created by migration 001. Tests never truncate senders.
const seedSenderID = "11111111-1111-1111-1111-111111111111"

// base is the fixed clock of every test. The database default NOW() would not match
// the worker's clock (design section 12), so the times the code under test compares
// are set explicitly. created_at is left to NOW() except where order matters, and
// those tests set it with setRecipientCreatedAt.
var base = time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)

func TestMain(m *testing.M) {
	flag.Parse()

	log := logging.NewSlogLogger(*debug)

	pool, err := testutil.NewTestPGXPool(log)
	if err != nil {
		// already printed the cause
		os.Exit(1)
	}
	testPool = pool
	testRepo = NewPGXRepository(pool)

	status := m.Run()

	testPool.Close()

	os.Exit(status)
}

/* HELPERS */

// truncate empties messages (cascades to message_recipients), contacts and groups
// (cascades to group members). Never senders.
func truncate(t *testing.T) {
	t.Helper()
	testutil.Truncate(t, testPool, "messages")
	testutil.Truncate(t, testPool, "contacts")
	testutil.Truncate(t, testPool, "contact_groups")
}

// insertContact adds a contact and returns its id.
func insertContact(t *testing.T, name, number string) uuid.UUID {
	t.Helper()
	const query = `INSERT INTO contacts (name, number) VALUES ($1, $2) RETURNING id`
	var id uuid.UUID
	if err := testPool.QueryRow(context.Background(), query, name, number).Scan(&id); err != nil {
		t.Fatalf("insert contact: %v", err)
	}
	return id
}

// insertGroup adds a group owned by the seed sender and returns its id.
func insertGroup(t *testing.T, name string) uuid.UUID {
	t.Helper()
	const query = `INSERT INTO contact_groups (sender_id, name) VALUES ($1, $2) RETURNING id`
	var id uuid.UUID
	if err := testPool.QueryRow(context.Background(), query, seedSenderID, name).Scan(&id); err != nil {
		t.Fatalf("insert group: %v", err)
	}
	return id
}

// addMember puts a contact in a group.
func addMember(t *testing.T, groupID, contactID uuid.UUID) {
	t.Helper()
	const query = `INSERT INTO contact_group_members (group_id, contact_id) VALUES ($1, $2)`
	if _, err := testPool.Exec(context.Background(), query, groupID, contactID); err != nil {
		t.Fatalf("add member: %v", err)
	}
}

// setRecipientCreatedAt gives a recipient an explicit created_at, for ordering tests.
func setRecipientCreatedAt(t *testing.T, id uuid.UUID, at time.Time) {
	t.Helper()
	if _, err := testPool.Exec(context.Background(), `UPDATE message_recipients SET created_at = $2 WHERE id = $1`, id, at); err != nil {
		t.Fatalf("set recipient created_at: %v", err)
	}
}

// recipientKey identifies a resolved recipient for order-independent comparison.
func recipientKey(r resolvedRecipient) string {
	group := "direct"
	if r.GroupID != uuid.Nil {
		group = r.GroupID.String()
	}
	return r.ContactID.String() + "|" + group + "|" + r.Number
}

// requireSameRecipients compares resolved recipients ignoring order (the SQL has no ORDER BY).
func requireSameRecipients(t *testing.T, got []resolvedRecipient, want ...resolvedRecipient) {
	t.Helper()
	counts := map[string]int{}
	for _, r := range want {
		counts[recipientKey(r)]++
	}
	for _, r := range got {
		counts[recipientKey(r)]--
	}
	for k, n := range counts {
		if n != 0 {
			t.Errorf("recipient %s: want minus got = %d (positive: missing, negative: unexpected); got %v", k, n, got)
		}
	}
	if len(got) != len(want) {
		t.Errorf("got %d recipients, want %d: %v", len(got), len(want), got)
	}
}

// requireIDs checks a not-found list: exact order, and non-nil.
func requireIDs(t *testing.T, what string, got []uuid.UUID, want ...uuid.UUID) {
	t.Helper()
	if got == nil {
		t.Errorf("%s is nil, want a non-nil slice", what)
	}
	if len(got) != len(want) {
		t.Fatalf("%s = %v, want %v", what, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%s = %v, want %v", what, got, want)
			return
		}
	}
}

// countRows returns the number of rows in messages or message_recipients.
func countRows(t *testing.T, table string) int {
	t.Helper()
	var query string
	switch table {
	case "messages":
		const q = `SELECT count(*) FROM messages`
		query = q
	case "message_recipients":
		const q = `SELECT count(*) FROM message_recipients`
		query = q
	default:
		t.Fatalf("countRows: unsupported table %q", table)
	}
	var n int
	if err := testPool.QueryRow(context.Background(), query).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

// insertMessage adds a message from the seed sender and returns its id.
func insertMessage(t *testing.T, body string) uuid.UUID {
	t.Helper()
	const query = `INSERT INTO messages (sender_id, body) VALUES ($1, $2) RETURNING id`
	var id uuid.UUID
	if err := testPool.QueryRow(context.Background(), query, seedSenderID, body).Scan(&id); err != nil {
		t.Fatalf("insert message: %v", err)
	}
	return id
}

// insertRecipient adds a recipient with explicit times. claimedAt must be set exactly
// when status is 'sending' (a CHECK in the table enforces it).
func insertRecipient(t *testing.T, messageID uuid.UUID, phone, status string, next time.Time, claimedAt *time.Time) uuid.UUID {
	t.Helper()
	const query = `
		INSERT INTO message_recipients (message_id, phone_number, status, next_attempt_at, claimed_at)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id`
	var id uuid.UUID
	if err := testPool.QueryRow(context.Background(), query, messageID, phone, status, next, claimedAt).Scan(&id); err != nil {
		t.Fatalf("insert recipient: %v", err)
	}
	return id
}

// recipientRow is one message_recipients row. Nullable columns are pointers.
type recipientRow struct {
	Status            string
	Attempts          int
	ClaimedAt         *time.Time
	NextAttemptAt     time.Time
	SentAt            *time.Time
	ErrorMessage      *string
	ProviderName      *string
	ProviderMessageID *string
}

// String prints NULL as NULL, so failure messages and row comparisons are readable.
func (r recipientRow) String() string {
	return fmt.Sprintf("status=%s attempts=%d claimed_at=%s next_attempt_at=%s sent_at=%s error_message=%s provider_name=%s provider_message_id=%s",
		r.Status, r.Attempts, timeOrNull(r.ClaimedAt), r.NextAttemptAt.UTC().Format(time.RFC3339), timeOrNull(r.SentAt),
		textOrNull(r.ErrorMessage), textOrNull(r.ProviderName), textOrNull(r.ProviderMessageID))
}

func timeOrNull(v *time.Time) string {
	if v == nil {
		return "NULL"
	}
	return v.UTC().Format(time.RFC3339)
}

func textOrNull(v *string) string {
	if v == nil {
		return "NULL"
	}
	return fmt.Sprintf("%q", *v)
}

// readRecipient loads one recipient row.
func readRecipient(t *testing.T, id uuid.UUID) recipientRow {
	t.Helper()
	const query = `
		SELECT status, attempts, claimed_at, next_attempt_at, sent_at, error_message, provider_name, provider_message_id
		FROM message_recipients WHERE id = $1`
	var r recipientRow
	err := testPool.QueryRow(context.Background(), query, id).Scan(
		&r.Status, &r.Attempts, &r.ClaimedAt, &r.NextAttemptAt, &r.SentAt, &r.ErrorMessage, &r.ProviderName, &r.ProviderMessageID,
	)
	if err != nil {
		t.Fatalf("read recipient %s: %v", id, err)
	}
	return r
}

// seedSenderNumber returns the seed sender's phone number.
func seedSenderNumber(t *testing.T) string {
	t.Helper()
	var number string
	err := testPool.QueryRow(context.Background(), `SELECT phonenumber FROM senders WHERE id = $1`, seedSenderID).Scan(&number)
	if err != nil {
		t.Fatalf("read seed sender: %v", err)
	}
	return number
}

// insertSending adds a recipient that is already 'sending', claimed at the given time.
func insertSending(t *testing.T, messageID uuid.UUID, claimedAt time.Time) uuid.UUID {
	t.Helper()
	return insertRecipient(t, messageID, "+358400000000", "sending", base, &claimedAt)
}

func requireTimeEqual(t *testing.T, what string, got *time.Time, want time.Time) {
	t.Helper()
	if got == nil || !got.Equal(want) {
		t.Errorf("%s = %s, want %s", what, timeOrNull(got), want.UTC().Format(time.RFC3339))
	}
}

func requireText(t *testing.T, what string, got *string, want string) {
	t.Helper()
	if got == nil || *got != want {
		t.Errorf("%s = %s, want %q", what, textOrNull(got), want)
	}
}

func requireNull(t *testing.T, what string, got any) {
	t.Helper()
	switch v := got.(type) {
	case *string:
		if v != nil {
			t.Errorf("%s = %s, want NULL", what, textOrNull(v))
		}
	case *time.Time:
		if v != nil {
			t.Errorf("%s = %s, want NULL", what, timeOrNull(v))
		}
	default:
		t.Fatalf("requireNull: unsupported type %T", got)
	}
}

/* TESTS */

func TestRepositoryClaimNext(t *testing.T) {
	t.Run("takes the oldest due recipient and marks it sending", func(t *testing.T) {
		truncate(t)
		msg := insertMessage(t, "hello there")
		insertRecipient(t, msg, "+358400000002", "pending", base.Add(-1*time.Minute), nil)
		oldest := insertRecipient(t, msg, "+358400000001", "pending", base.Add(-10*time.Minute), nil)

		got, err := testRepo.claimNext(context.Background(), base)
		if err != nil {
			t.Fatalf("claimNext: %v", err)
		}

		if got.ID != oldest {
			t.Errorf("claimed id = %s, want the oldest %s", got.ID, oldest)
		}
		if got.MessageID != msg {
			t.Errorf("MessageID = %s, want %s", got.MessageID, msg)
		}
		if got.To != "+358400000001" {
			t.Errorf("To = %q, want the recipient's number +358400000001", got.To)
		}
		if want := seedSenderNumber(t); got.From != want {
			t.Errorf("From = %q, want the sender's number %q", got.From, want)
		}
		if got.Body != "hello there" {
			t.Errorf("Body = %q, want %q", got.Body, "hello there")
		}
		if got.Attempts != 1 {
			t.Errorf("Attempts = %d, want 1", got.Attempts)
		}

		row := readRecipient(t, oldest)
		if row.Status != "sending" {
			t.Errorf("status = %q, want sending (%s)", row.Status, row)
		}
		if row.Attempts != 1 {
			t.Errorf("attempts = %d, want 1", row.Attempts)
		}
		requireTimeEqual(t, "claimed_at", row.ClaimedAt, base)
	})

	t.Run("skips a recipient that is not due yet and returns not found when nothing is due", func(t *testing.T) {
		truncate(t)
		msg := insertMessage(t, "later")
		future := insertRecipient(t, msg, "+358400000001", "pending", base.Add(time.Second), nil)

		_, err := testRepo.claimNext(context.Background(), base)

		if !errors.Is(err, errNotFound) {
			t.Fatalf("err = %v, want it to wrap errNotFound", err)
		}
		if row := readRecipient(t, future); row.Status != "pending" || row.Attempts != 0 {
			t.Errorf("row changed: %s", row)
		}
	})

	t.Run("skips a row another transaction has locked instead of waiting", func(t *testing.T) {
		truncate(t)
		msg := insertMessage(t, "locked")
		locked := insertRecipient(t, msg, "+358400000001", "pending", base.Add(-10*time.Minute), nil)
		second := insertRecipient(t, msg, "+358400000002", "pending", base.Add(-5*time.Minute), nil)

		ctx := context.Background()
		tx, err := testPool.Begin(ctx)
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		t.Cleanup(func() {
			if err := tx.Rollback(ctx); err != nil {
				t.Errorf("rollback: %v", err)
			}
		})
		if _, err := tx.Exec(ctx, `SELECT id FROM message_recipients WHERE id = $1 FOR UPDATE`, locked); err != nil {
			t.Fatalf("lock row: %v", err)
		}

		// A timeout turns "waits for the lock" into a failure instead of a hang.
		claimCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		got, err := testRepo.claimNext(claimCtx, base)
		if err != nil {
			t.Fatalf("claimNext: %v", err)
		}

		if got.ID != second {
			t.Errorf("claimed id = %s, want the unlocked row %s", got.ID, second)
		}
		if row := readRecipient(t, second); row.Status != "sending" {
			t.Errorf("second row: %s, want status sending", row)
		}
	})

	t.Run("a claimed row is not claimed again", func(t *testing.T) {
		truncate(t)
		msg := insertMessage(t, "two rows")
		insertRecipient(t, msg, "+358400000001", "pending", base.Add(-10*time.Minute), nil)
		insertRecipient(t, msg, "+358400000002", "pending", base.Add(-5*time.Minute), nil)

		first, err := testRepo.claimNext(context.Background(), base)
		if err != nil {
			t.Fatalf("first claimNext: %v", err)
		}
		second, err := testRepo.claimNext(context.Background(), base)
		if err != nil {
			t.Fatalf("second claimNext: %v", err)
		}
		_, err = testRepo.claimNext(context.Background(), base)

		if first.ID == second.ID {
			t.Errorf("both claims returned %s", first.ID)
		}
		if !errors.Is(err, errNotFound) {
			t.Errorf("third claimNext err = %v, want it to wrap errNotFound", err)
		}
	})

	t.Run("counts on from the stored attempts", func(t *testing.T) {
		truncate(t)
		msg := insertMessage(t, "third try")
		id := insertRecipient(t, msg, "+358400000001", "pending", base, nil)
		_, err := testPool.Exec(context.Background(), `UPDATE message_recipients SET attempts = 2 WHERE id = $1`, id)
		if err != nil {
			t.Fatalf("set attempts: %v", err)
		}

		got, err := testRepo.claimNext(context.Background(), base)
		if err != nil {
			t.Fatalf("claimNext: %v", err)
		}

		if got.Attempts != 3 {
			t.Errorf("Attempts = %d, want 3", got.Attempts)
		}
		if row := readRecipient(t, id); row.Attempts != 3 {
			t.Errorf("stored attempts = %d, want 3 (%s)", row.Attempts, row)
		}
	})

	t.Run("never claims a failed or sent row", func(t *testing.T) {
		truncate(t)
		msg := insertMessage(t, "finished")
		failed := insertSending(t, msg, base.Add(-time.Hour))
		if n, err := testRepo.failStale(context.Background(), base); err != nil || n != 1 {
			t.Fatalf("failStale = %d, %v, want 1, nil", n, err)
		}
		sent := insertSending(t, msg, base)
		if err := testRepo.markSent(context.Background(), sent, base, "twilio", "SM1"); err != nil {
			t.Fatalf("markSent: %v", err)
		}
		failedBefore := readRecipient(t, failed)
		sentBefore := readRecipient(t, sent)

		_, err := testRepo.claimNext(context.Background(), base)

		if !errors.Is(err, errNotFound) {
			t.Fatalf("err = %v, want it to wrap errNotFound", err)
		}
		if after := readRecipient(t, failed); after.String() != failedBefore.String() {
			t.Errorf("failed row changed\n before: %s\n after:  %s", failedBefore, after)
		}
		if after := readRecipient(t, sent); after.String() != sentBefore.String() {
			t.Errorf("sent row changed\n before: %s\n after:  %s", sentBefore, after)
		}
	})
}

func TestRepositoryMarkSent(t *testing.T) {
	t.Run("stores the result and clears the claim", func(t *testing.T) {
		truncate(t)
		msg := insertMessage(t, "sent")
		id := insertSending(t, msg, base)
		sentAt := base.Add(2 * time.Second)

		err := testRepo.markSent(context.Background(), id, sentAt, "twilio", "SM123")
		if err != nil {
			t.Fatalf("markSent: %v", err)
		}

		row := readRecipient(t, id)
		if row.Status != "sent" {
			t.Errorf("status = %q, want sent (%s)", row.Status, row)
		}
		requireTimeEqual(t, "sent_at", row.SentAt, sentAt)
		requireText(t, "provider_name", row.ProviderName, "twilio")
		requireText(t, "provider_message_id", row.ProviderMessageID, "SM123")
		requireNull(t, "error_message", row.ErrorMessage)
		requireNull(t, "claimed_at", row.ClaimedAt)
	})

	t.Run("records a late success on a row failStale already failed", func(t *testing.T) {
		truncate(t)
		msg := insertMessage(t, "late")
		id := insertSending(t, msg, base.Add(-time.Hour))
		if n, err := testRepo.failStale(context.Background(), base); err != nil || n != 1 {
			t.Fatalf("failStale = %d, %v, want 1, nil", n, err)
		}
		sentAt := base.Add(time.Minute)

		err := testRepo.markSent(context.Background(), id, sentAt, "twilio", "SM9")
		if err != nil {
			t.Fatalf("markSent: %v", err)
		}

		row := readRecipient(t, id)
		if row.Status != "sent" {
			t.Errorf("status = %q, want sent (%s)", row.Status, row)
		}
		requireTimeEqual(t, "sent_at", row.SentAt, sentAt)
		requireText(t, "provider_name", row.ProviderName, "twilio")
		requireText(t, "provider_message_id", row.ProviderMessageID, "SM9")
		requireNull(t, "error_message", row.ErrorMessage)
		requireNull(t, "claimed_at", row.ClaimedAt)
	})

	t.Run("stores an empty provider id as NULL", func(t *testing.T) {
		truncate(t)
		msg := insertMessage(t, "sent")
		id := insertSending(t, msg, base)

		err := testRepo.markSent(context.Background(), id, base, "dryrun", "")
		if err != nil {
			t.Fatalf("markSent: %v", err)
		}

		row := readRecipient(t, id)
		requireText(t, "provider_name", row.ProviderName, "dryrun")
		requireNull(t, "provider_message_id", row.ProviderMessageID)
	})

	t.Run("stores an empty provider name as NULL", func(t *testing.T) {
		// The worker always passes a provider name (design section 7). This pins what
		// the database stores if it doesn't.
		truncate(t)
		msg := insertMessage(t, "sent")
		id := insertSending(t, msg, base)

		err := testRepo.markSent(context.Background(), id, base, "", "SM1")
		if err != nil {
			t.Fatalf("markSent: %v", err)
		}

		row := readRecipient(t, id)
		requireNull(t, "provider_name", row.ProviderName)
		requireText(t, "provider_message_id", row.ProviderMessageID, "SM1")
	})

	t.Run("keeps the attempt count", func(t *testing.T) {
		truncate(t)
		msg := insertMessage(t, "sent")
		id := insertRecipient(t, msg, "+358400000001", "pending", base, nil)
		if _, err := testRepo.claimNext(context.Background(), base); err != nil {
			t.Fatalf("claimNext: %v", err)
		}

		err := testRepo.markSent(context.Background(), id, base, "twilio", "SM1")
		if err != nil {
			t.Fatalf("markSent: %v", err)
		}

		if row := readRecipient(t, id); row.Attempts != 1 {
			t.Errorf("attempts = %d, want 1 (%s)", row.Attempts, row)
		}
	})
}

func TestRepositoryMarkRetry(t *testing.T) {
	t.Run("puts the row back to pending for the new time", func(t *testing.T) {
		truncate(t)
		msg := insertMessage(t, "retry")
		id := insertSending(t, msg, base)
		next := base.Add(5 * time.Minute)

		err := testRepo.markRetry(context.Background(), id, next, "provider busy")
		if err != nil {
			t.Fatalf("markRetry: %v", err)
		}

		row := readRecipient(t, id)
		if row.Status != "pending" {
			t.Errorf("status = %q, want pending (%s)", row.Status, row)
		}
		if !row.NextAttemptAt.Equal(next) {
			t.Errorf("next_attempt_at = %s, want %s", row.NextAttemptAt.UTC(), next)
		}
		requireText(t, "error_message", row.ErrorMessage, "provider busy")
		requireNull(t, "claimed_at", row.ClaimedAt)

		// Not due one second before, due at the time.
		_, err = testRepo.claimNext(context.Background(), next.Add(-time.Second))
		if !errors.Is(err, errNotFound) {
			t.Errorf("claimNext before the retry time: err = %v, want it to wrap errNotFound", err)
		}
		got, err := testRepo.claimNext(context.Background(), next)
		if err != nil {
			t.Fatalf("claimNext at the retry time: %v", err)
		}
		if got.ID != id {
			t.Errorf("claimed id = %s, want %s", got.ID, id)
		}
	})

	t.Run("keeps the attempt count, so the next claim makes it 2", func(t *testing.T) {
		truncate(t)
		msg := insertMessage(t, "retry")
		id := insertRecipient(t, msg, "+358400000001", "pending", base, nil)
		first, err := testRepo.claimNext(context.Background(), base)
		if err != nil {
			t.Fatalf("first claimNext: %v", err)
		}
		if first.Attempts != 1 {
			t.Fatalf("first claim Attempts = %d, want 1", first.Attempts)
		}
		next := base.Add(5 * time.Minute)

		if err := testRepo.markRetry(context.Background(), id, next, "provider busy"); err != nil {
			t.Fatalf("markRetry: %v", err)
		}

		if row := readRecipient(t, id); row.Attempts != 1 {
			t.Errorf("attempts after markRetry = %d, want 1 (%s)", row.Attempts, row)
		}
		second, err := testRepo.claimNext(context.Background(), next)
		if err != nil {
			t.Fatalf("second claimNext: %v", err)
		}
		if second.Attempts != 2 {
			t.Errorf("second claim Attempts = %d, want 2", second.Attempts)
		}
	})

	t.Run("stores an empty reason as NULL", func(t *testing.T) {
		t.Skip("this definitely needs rewrite")
		// The worker always passes a reason (design section 7). This pins what the
		// database stores if it doesn't. thank you claude for the most useless test
		truncate(t)
		msg := insertMessage(t, "retry")
		id := insertSending(t, msg, base)

		err := testRepo.markRetry(context.Background(), id, base.Add(time.Minute), "")
		if err != nil {
			t.Fatalf("markRetry: %v", err)
		}

		row := readRecipient(t, id)
		if row.Status != "pending" {
			t.Errorf("status = %q, want pending (%s)", row.Status, row)
		}
		requireNull(t, "error_message", row.ErrorMessage)
	})
}

func TestRepositoryMarkFailed(t *testing.T) {
	t.Run("gives up on the row, stores the reason and clears the claim", func(t *testing.T) {
		truncate(t)
		msg := insertMessage(t, "fail")
		id := insertSending(t, msg, base)

		err := testRepo.markFailed(context.Background(), id, "invalid number")
		if err != nil {
			t.Fatalf("markFailed: %v", err)
		}

		row := readRecipient(t, id)
		if row.Status != "failed" {
			t.Errorf("status = %q, want failed (%s)", row.Status, row)
		}
		requireText(t, "error_message", row.ErrorMessage, "invalid number")
		requireNull(t, "claimed_at", row.ClaimedAt)
	})

	t.Run("keeps the attempt count", func(t *testing.T) {
		truncate(t)
		msg := insertMessage(t, "fail")
		id := insertRecipient(t, msg, "+358400000001", "pending", base, nil)
		if _, err := testRepo.claimNext(context.Background(), base); err != nil {
			t.Fatalf("claimNext: %v", err)
		}

		err := testRepo.markFailed(context.Background(), id, "invalid number")
		if err != nil {
			t.Fatalf("markFailed: %v", err)
		}

		if row := readRecipient(t, id); row.Attempts != 1 {
			t.Errorf("attempts = %d, want 1 (%s)", row.Attempts, row)
		}
	})

	t.Run("stores an empty reason as NULL", func(t *testing.T) {
		t.Skip("this definitely needs rewrite")
		// The worker always passes a reason (design section 7). This pins what the
		// database stores if it doesn't.
		// another great success
		truncate(t)
		msg := insertMessage(t, "fail")
		id := insertSending(t, msg, base)

		err := testRepo.markFailed(context.Background(), id, "")
		if err != nil {
			t.Fatalf("markFailed: %v", err)
		}

		row := readRecipient(t, id)
		if row.Status != "failed" {
			t.Errorf("status = %q, want failed (%s)", row.Status, row)
		}
		requireNull(t, "error_message", row.ErrorMessage)
	})
}

// A slow send can finish after failStale gave up on it. A late retry or failure must not
// overwrite the row. A late success may (design section 8), but only on a row failStale
// failed, see TestRepositoryMarkSent.
func TestRepositoryMarkRejectsRowsItMayNotChange(t *testing.T) {
	ctx := context.Background()

	// assertNotFoundAndUnchanged runs call against the row built by setup.
	assertNotFoundAndUnchanged := func(t *testing.T, setup func(t *testing.T, msg uuid.UUID) uuid.UUID, call func(id uuid.UUID) error) {
		t.Helper()
		truncate(t)
		id := setup(t, insertMessage(t, "late"))
		before := readRecipient(t, id)

		err := call(id)

		if !errors.Is(err, errNotFound) {
			t.Errorf("err = %v, want it to wrap errNotFound", err)
		}
		if after := readRecipient(t, id); after.String() != before.String() {
			t.Errorf("row changed\n before: %s\n after:  %s", before, after)
		}
	}
	failedByStale := func(t *testing.T, msg uuid.UUID) uuid.UUID {
		id := insertSending(t, msg, base.Add(-time.Hour))
		if n, err := testRepo.failStale(ctx, base); err != nil || n != 1 {
			t.Fatalf("failStale = %d, %v, want 1, nil", n, err)
		}
		return id
	}
	stillPending := func(t *testing.T, msg uuid.UUID) uuid.UUID {
		return insertRecipient(t, msg, "+358400000001", "pending", base, nil)
	}

	t.Run("markRetry and markFailed", func(t *testing.T) {
		marks := []struct {
			name string
			call func(id uuid.UUID) error
		}{
			{name: "markRetry", call: func(id uuid.UUID) error { return testRepo.markRetry(ctx, id, base.Add(time.Hour), "later") }},
			{name: "markFailed", call: func(id uuid.UUID) error { return testRepo.markFailed(ctx, id, "late failure") }},
		}
		rows := []struct {
			name  string
			setup func(t *testing.T, msg uuid.UUID) uuid.UUID
		}{
			{name: "failed by failStale", setup: failedByStale},
			{name: "still pending", setup: stillPending},
		}
		for _, m := range marks {
			for _, r := range rows {
				t.Run(m.name+" on a row "+r.name+" returns not found and changes nothing", func(t *testing.T) {
					assertNotFoundAndUnchanged(t, r.setup, m.call)
				})
			}
		}
	})

	t.Run("markSent", func(t *testing.T) {
		call := func(id uuid.UUID) error { return testRepo.markSent(ctx, id, base, "twilio", "SM1") }
		rows := []struct {
			name  string
			setup func(t *testing.T, msg uuid.UUID) uuid.UUID
		}{
			{name: "failed by markFailed for another reason", setup: func(t *testing.T, msg uuid.UUID) uuid.UUID {
				id := insertSending(t, msg, base)
				if err := testRepo.markFailed(ctx, id, "invalid number"); err != nil {
					t.Fatalf("markFailed: %v", err)
				}
				return id
			}},
			{name: "already sent", setup: func(t *testing.T, msg uuid.UUID) uuid.UUID {
				id := insertSending(t, msg, base)
				if err := testRepo.markSent(ctx, id, base, "twilio", "SM0"); err != nil {
					t.Fatalf("markSent: %v", err)
				}
				return id
			}},
			{name: "still pending", setup: stillPending},
		}
		for _, r := range rows {
			t.Run("on a row "+r.name+" returns not found and changes nothing", func(t *testing.T) {
				assertNotFoundAndUnchanged(t, r.setup, call)
			})
		}
	})
}

func TestRepositoryFailStale(t *testing.T) {
	t.Run("fails only sending rows claimed before the cutoff", func(t *testing.T) {
		truncate(t)
		msg := insertMessage(t, "stale")
		cutoff := base
		atCutoff := insertSending(t, msg, cutoff)
		older := insertSending(t, msg, cutoff.Add(-time.Second))
		pending := insertRecipient(t, msg, "+358400000001", "pending", cutoff.Add(-time.Hour), nil)
		pendingBefore := readRecipient(t, pending)

		n, err := testRepo.failStale(context.Background(), cutoff)
		if err != nil {
			t.Fatalf("failStale: %v", err)
		}

		if n != 1 {
			t.Errorf("failStale returned %d, want 1", n)
		}
		row := readRecipient(t, older)
		if row.Status != "failed" {
			t.Errorf("older row status = %q, want failed (%s)", row.Status, row)
		}
		requireText(t, "older error_message", row.ErrorMessage, "outcome unknown: claim expired")
		requireNull(t, "older claimed_at", row.ClaimedAt)

		if row := readRecipient(t, atCutoff); row.Status != "sending" {
			t.Errorf("row claimed exactly at the cutoff: %s, want it still sending", row)
		}
		if after := readRecipient(t, pending); after.String() != pendingBefore.String() {
			t.Errorf("pending row changed\n before: %s\n after:  %s", pendingBefore, after)
		}
	})
}

func TestRepositorySenderNumber(t *testing.T) {
	ctx := context.Background()

	t.Run("returns the number of the sender", func(t *testing.T) {
		truncate(t)

		got, err := testRepo.senderNumber(ctx, uuid.MustParse(seedSenderID))
		if err != nil {
			t.Fatalf("senderNumber: %v", err)
		}

		if want := seedSenderNumber(t); got != want {
			t.Errorf("number = %q, want %q", got, want)
		}
	})

	t.Run("returns not found for an unknown sender", func(t *testing.T) {
		truncate(t)

		_, err := testRepo.senderNumber(ctx, uuid.New())

		if !errors.Is(err, errNotFound) {
			t.Errorf("err = %v, want it to wrap errNotFound", err)
		}
	})
}

func TestRepositoryResolve(t *testing.T) {
	t.Skip("till group resolving is fixed")
	ctx := context.Background()

	// One setup for all cases: contacts A, B, C; G1 has B and C; G2 is empty.
	// Legacy has a number that isn't E.164 (raw SQL, no validation) and is the
	// only member of G3. Tests only read, so it is built once.
	truncate(t)
	a := insertContact(t, "A", "+358400000001")
	b := insertContact(t, "B", "+358400000002")
	c := insertContact(t, "C", "+358400000003")
	g1 := insertGroup(t, "G1")
	g2 := insertGroup(t, "G2")
	addMember(t, g1, b)
	addMember(t, g1, c)
	legacy := insertContact(t, "Legacy", "040 1234567")
	g3 := insertGroup(t, "G3")
	addMember(t, g3, legacy)

	t.Run("returns a direct contact without a group and group members with their group", func(t *testing.T) {
		res, err := testRepo.resolve(ctx, []uuid.UUID{a}, []uuid.UUID{g1})
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}

		requireSameRecipients(t, res.Recipients,
			resolvedRecipient{ContactID: a, Number: "+358400000001"},
			resolvedRecipient{ContactID: b, GroupID: g1, Number: "+358400000002"},
			resolvedRecipient{ContactID: c, GroupID: g1, Number: "+358400000003"},
		)
		requireIDs(t, "NotFoundContactIDs", res.NotFoundContactIDs)
		requireIDs(t, "NotFoundGroupIDs", res.NotFoundGroupIDs)
	})

	t.Run("keeps duplicates, deduplicating is the service's job", func(t *testing.T) {
		// B is named directly and is also a member of G1.
		res, err := testRepo.resolve(ctx, []uuid.UUID{b}, []uuid.UUID{g1})
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}

		requireSameRecipients(t, res.Recipients,
			resolvedRecipient{ContactID: b, Number: "+358400000002"},
			resolvedRecipient{ContactID: b, GroupID: g1, Number: "+358400000002"},
			resolvedRecipient{ContactID: c, GroupID: g1, Number: "+358400000003"},
		)
	})

	t.Run("lists unknown contacts and groups in the order of the request", func(t *testing.T) {
		unknownC1, unknownC2 := uuid.New(), uuid.New()
		unknownG1, unknownG2 := uuid.New(), uuid.New()

		res, err := testRepo.resolve(ctx,
			[]uuid.UUID{unknownC2, a, unknownC1},
			[]uuid.UUID{unknownG2, g1, unknownG1},
		)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}

		requireIDs(t, "NotFoundContactIDs", res.NotFoundContactIDs, unknownC2, unknownC1)
		requireIDs(t, "NotFoundGroupIDs", res.NotFoundGroupIDs, unknownG2, unknownG1)
	})

	t.Run("finds an empty group and adds no recipients for it", func(t *testing.T) {
		res, err := testRepo.resolve(ctx, nil, []uuid.UUID{g2})
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}

		requireIDs(t, "NotFoundGroupIDs", res.NotFoundGroupIDs)
		requireSameRecipients(t, res.Recipients)
	})

	t.Run("resolves members, an empty group and an unknown group in one call", func(t *testing.T) {
		unknown := uuid.New()

		res, err := testRepo.resolve(ctx, nil, []uuid.UUID{g1, g2, unknown})
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}

		requireSameRecipients(t, res.Recipients,
			resolvedRecipient{ContactID: b, GroupID: g1, Number: "+358400000002"},
			resolvedRecipient{ContactID: c, GroupID: g1, Number: "+358400000003"},
		)
		// g2 is found, just empty, so only the unknown group is reported.
		requireIDs(t, "NotFoundGroupIDs", res.NotFoundGroupIDs, unknown)
	})

	t.Run("returns a contact listed twice once", func(t *testing.T) {
		res, err := testRepo.resolve(ctx, []uuid.UUID{a, a}, nil)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}

		requireSameRecipients(t, res.Recipients, resolvedRecipient{ContactID: a, Number: "+358400000001"})
		requireIDs(t, "NotFoundContactIDs", res.NotFoundContactIDs)
	})

	t.Run("returns each member once for a group listed twice", func(t *testing.T) {
		res, err := testRepo.resolve(ctx, nil, []uuid.UUID{g1, g1})
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}

		requireSameRecipients(t, res.Recipients,
			resolvedRecipient{ContactID: b, GroupID: g1, Number: "+358400000002"},
			resolvedRecipient{ContactID: c, GroupID: g1, Number: "+358400000003"},
		)
		requireIDs(t, "NotFoundGroupIDs", res.NotFoundGroupIDs)
	})

	t.Run("lists an unknown ID as many times as it was sent", func(t *testing.T) {
		// Current behavior. Slice 5's validate() removes duplicate IDs before resolve (notes).
		unknownContact, unknownGroup := uuid.New(), uuid.New()

		res, err := testRepo.resolve(ctx,
			[]uuid.UUID{unknownContact, unknownContact},
			[]uuid.UUID{unknownGroup, unknownGroup},
		)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}

		requireIDs(t, "NotFoundContactIDs", res.NotFoundContactIDs, unknownContact, unknownContact)
		requireIDs(t, "NotFoundGroupIDs", res.NotFoundGroupIDs, unknownGroup, unknownGroup)
	})

	t.Run("returns a stored number as it is, also one that isn't E.164", func(t *testing.T) {
		// Rows from before D05 can hold any text. The service validates the number
		// (design section 2, step 4).
		res, err := testRepo.resolve(ctx, []uuid.UUID{legacy}, []uuid.UUID{g3})
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}

		requireSameRecipients(t, res.Recipients,
			resolvedRecipient{ContactID: legacy, Number: "040 1234567"},
			resolvedRecipient{ContactID: legacy, GroupID: g3, Number: "040 1234567"},
		)
	})

	t.Run("returns empty non-nil slices for nil and empty input", func(t *testing.T) {
		inputs := []struct {
			name       string
			contactIDs []uuid.UUID
			groupIDs   []uuid.UUID
		}{
			{name: "nil", contactIDs: nil, groupIDs: nil},
			{name: "empty", contactIDs: []uuid.UUID{}, groupIDs: []uuid.UUID{}},
		}
		for _, in := range inputs {
			t.Run(in.name, func(t *testing.T) {
				res, err := testRepo.resolve(ctx, in.contactIDs, in.groupIDs)
				if err != nil {
					t.Fatalf("resolve: %v", err)
				}

				if res.Recipients == nil || len(res.Recipients) != 0 {
					t.Errorf("Recipients = %#v, want empty non-nil", res.Recipients)
				}
				requireIDs(t, "NotFoundContactIDs", res.NotFoundContactIDs)
				requireIDs(t, "NotFoundGroupIDs", res.NotFoundGroupIDs)
			})
		}
	})
}

func TestRepositoryCreateMessage(t *testing.T) {
	ctx := context.Background()
	sender := uuid.MustParse(seedSenderID)

	t.Run("saves the message and its recipients with the caller's clock", func(t *testing.T) {
		truncate(t)
		direct, grouped, noNumber := uuid.New(), uuid.New(), uuid.New()
		group := uuid.New() // no FK on group_id, history outlives groups
		m := newMessage{
			SenderID: sender,
			Body:     "hello",
			Recipients: []newRecipient{
				{ContactID: direct, Number: "+358400000001", Status: "pending"},
				{ContactID: grouped, GroupID: group, Number: "+358400000002", Status: "pending"},
				{ContactID: noNumber, Number: "", Status: "failed", ErrorMessage: "no number"},
			},
		}

		id, err := testRepo.createMessage(ctx, m, base)
		if err != nil {
			t.Fatalf("createMessage: %v", err)
		}

		var gotSender uuid.UUID
		var body string
		var createdAt time.Time
		err = testPool.QueryRow(ctx, `SELECT sender_id, body, created_at FROM messages WHERE id = $1`, id).Scan(&gotSender, &body, &createdAt)
		if err != nil {
			t.Fatalf("read message: %v", err)
		}
		if gotSender != sender || body != "hello" || !createdAt.Equal(base) {
			t.Errorf("message = sender %s body %q created_at %s, want %s %q %s", gotSender, body, createdAt, sender, "hello", base)
		}

		type row struct {
			GroupID      *uuid.UUID
			Phone        string
			Status       string
			ErrorMessage *string
			NextAttempt  time.Time
			CreatedAt    time.Time
			Attempts     int
			ClaimedAt    *time.Time
		}
		rows := map[uuid.UUID]row{}
		q, err := testPool.Query(ctx, `
			SELECT contact_id, group_id, phone_number, status, error_message, next_attempt_at, created_at, attempts, claimed_at
			FROM message_recipients WHERE message_id = $1`, id)
		if err != nil {
			t.Fatalf("read recipients: %v", err)
		}
		defer q.Close()
		for q.Next() {
			var contact uuid.UUID
			var r row
			if err := q.Scan(&contact, &r.GroupID, &r.Phone, &r.Status, &r.ErrorMessage, &r.NextAttempt, &r.CreatedAt, &r.Attempts, &r.ClaimedAt); err != nil {
				t.Fatalf("scan recipient: %v", err)
			}
			rows[contact] = r
		}
		if len(rows) != 3 {
			t.Fatalf("got %d recipients, want 3: %v", len(rows), rows)
		}

		wants := []struct {
			name         string
			contact      uuid.UUID
			group        uuid.UUID
			phone        string
			status       string
			errorMessage string // "" means NULL
		}{
			{name: "direct pending", contact: direct, group: uuid.Nil, phone: "+358400000001", status: "pending", errorMessage: ""},
			{name: "group pending", contact: grouped, group: group, phone: "+358400000002", status: "pending", errorMessage: ""},
			{name: "failed without number", contact: noNumber, group: uuid.Nil, phone: "", status: "failed", errorMessage: "no number"},
		}
		for _, w := range wants {
			r := rows[w.contact]
			wantNull := w.group == uuid.Nil
			if (r.GroupID == nil) != wantNull || (!wantNull && *r.GroupID != w.group) {
				t.Errorf("%s: group_id NULL = %t (%v), want NULL = %t (%v)", w.name, r.GroupID == nil, r.GroupID, wantNull, w.group)
			}
			if r.Phone != w.phone || r.Status != w.status {
				t.Errorf("%s: phone %q status %q, want %q %q", w.name, r.Phone, r.Status, w.phone, w.status)
			}
			if w.errorMessage == "" {
				requireNull(t, w.name+": error_message", r.ErrorMessage)
			} else {
				requireText(t, w.name+": error_message", r.ErrorMessage, w.errorMessage)
			}
			requireTimeEqual(t, w.name+": next_attempt_at", &r.NextAttempt, base)
			requireTimeEqual(t, w.name+": created_at", &r.CreatedAt, base)
			if r.Attempts != 0 {
				t.Errorf("%s: attempts = %d, want 0", w.name, r.Attempts)
			}
			requireNull(t, w.name+": claimed_at", r.ClaimedAt)
		}
	})

	t.Run("returns errForeignKey for an unknown sender and saves nothing", func(t *testing.T) {
		truncate(t)
		m := newMessage{
			SenderID:   uuid.New(),
			Body:       "hello",
			Recipients: []newRecipient{{ContactID: uuid.New(), Number: "+358400000001", Status: "pending"}},
		}

		_, err := testRepo.createMessage(ctx, m, base)

		if !errors.Is(err, errForeignKey) {
			t.Errorf("err = %v, want it to wrap errForeignKey", err)
		}
		if n := countRows(t, "messages"); n != 0 {
			t.Errorf("messages has %d rows, want 0", n)
		}
	})

	t.Run("saves nothing when a recipient is rejected", func(t *testing.T) {
		truncate(t)
		// The middle recipient fails in the database, mid-batch: its number is longer
		// than the VARCHAR(30) column. The first one was already written by then.
		tooLong := "+" + strings.Repeat("1", 40)
		m := newMessage{
			SenderID: sender,
			Body:     "hello",
			Recipients: []newRecipient{
				{ContactID: uuid.New(), Number: "+358400000001", Status: "pending"},
				{ContactID: uuid.New(), Number: tooLong, Status: "pending"},
				{ContactID: uuid.New(), Number: "+358400000003", Status: "pending"},
			},
		}

		_, err := testRepo.createMessage(ctx, m, base)

		if err == nil {
			t.Fatal("createMessage succeeded, want an error")
		}
		if n := countRows(t, "messages"); n != 0 {
			t.Errorf("messages has %d rows, want 0 (rolled back)", n)
		}
		if n := countRows(t, "message_recipients"); n != 0 {
			t.Errorf("message_recipients has %d rows, want 0 (rolled back)", n)
		}
	})

	// The service validates first, so these are bug guards: nothing is saved.
	t.Run("rejects a message without recipients and saves nothing", func(t *testing.T) {
		rejected := []struct {
			name       string
			recipients []newRecipient
		}{
			{name: "nil recipients", recipients: nil},
			{name: "empty recipients", recipients: []newRecipient{}},
		}
		for _, tc := range rejected {
			t.Run(tc.name, func(t *testing.T) {
				truncate(t)
				m := newMessage{SenderID: sender, Body: "hello", Recipients: tc.recipients}

				_, err := testRepo.createMessage(ctx, m, base)

				if err == nil {
					t.Fatal("createMessage succeeded, want an error")
				}
				if n := countRows(t, "messages"); n != 0 {
					t.Errorf("messages has %d rows, want 0", n)
				}
				if n := countRows(t, "message_recipients"); n != 0 {
					t.Errorf("message_recipients has %d rows, want 0", n)
				}
			})
		}
	})

	t.Run("rejects a recipient status other than pending or failed and saves nothing", func(t *testing.T) {
		// Only the guard stops "sent"; "sending" also fails chk_message_recipients_claim (no claimed_at).
		rejected := []struct {
			name       string
			recipients []newRecipient
		}{
			{name: "sent", recipients: []newRecipient{
				{ContactID: uuid.New(), Number: "+358400000001", Status: "sent"},
			}},
			{name: "sending", recipients: []newRecipient{
				{ContactID: uuid.New(), Number: "+358400000001", Status: "sending"},
			}},
			{name: "one pending and one sent", recipients: []newRecipient{
				{ContactID: uuid.New(), Number: "+358400000001", Status: "pending"},
				{ContactID: uuid.New(), Number: "+358400000002", Status: "sent"},
			}},
		}
		for _, tc := range rejected {
			t.Run(tc.name, func(t *testing.T) {
				truncate(t)
				m := newMessage{SenderID: sender, Body: "hello", Recipients: tc.recipients}

				_, err := testRepo.createMessage(ctx, m, base)

				if err == nil {
					t.Fatal("createMessage succeeded, want an error")
				}
				if n := countRows(t, "messages"); n != 0 {
					t.Errorf("messages has %d rows, want 0", n)
				}
				if n := countRows(t, "message_recipients"); n != 0 {
					t.Errorf("message_recipients has %d rows, want 0", n)
				}
			})
		}
	})

	t.Run("stores a body of 1028 multi-byte characters intact", func(t *testing.T) {
		truncate(t)
		// 1028 is the VARCHAR(1028) of migration 005, which counts characters, not bytes.
		// Slice 5 adds the constant.
		body := strings.Repeat("ä", 1028)
		m := newMessage{
			SenderID:   sender,
			Body:       body,
			Recipients: []newRecipient{{ContactID: uuid.New(), Number: "+358400000001", Status: "pending"}},
		}

		id, err := testRepo.createMessage(ctx, m, base)
		if err != nil {
			t.Fatalf("createMessage: %v", err)
		}

		var got string
		if err := testPool.QueryRow(ctx, `SELECT body FROM messages WHERE id = $1`, id).Scan(&got); err != nil {
			t.Fatalf("read body: %v", err)
		}
		if got != body {
			t.Errorf("stored body has %d characters, want the %d sent, unchanged", len([]rune(got)), len([]rune(body)))
		}
	})

	t.Run("rejects a body the database can't store and saves nothing", func(t *testing.T) {
		rejected := []struct {
			name string
			body string
		}{
			{name: "1029 characters", body: strings.Repeat("ä", 1029)},
			{name: "a NUL byte", body: "hel\x00lo"},
		}
		for _, tc := range rejected {
			t.Run(tc.name, func(t *testing.T) {
				truncate(t)
				m := newMessage{
					SenderID:   sender,
					Body:       tc.body,
					Recipients: []newRecipient{{ContactID: uuid.New(), Number: "+358400000001", Status: "pending"}},
				}

				_, err := testRepo.createMessage(ctx, m, base)

				if err == nil {
					t.Fatal("createMessage succeeded, want an error")
				}
				if n := countRows(t, "messages"); n != 0 {
					t.Errorf("messages has %d rows, want 0", n)
				}
				if n := countRows(t, "message_recipients"); n != 0 {
					t.Errorf("message_recipients has %d rows, want 0", n)
				}
			})
		}
	})
}

func TestRepositoryGetMessage(t *testing.T) {
	ctx := context.Background()

	t.Run("returns not found for an unknown message", func(t *testing.T) {
		truncate(t)

		_, err := testRepo.getMessage(ctx, uuid.New())

		if !errors.Is(err, errNotFound) {
			t.Errorf("err = %v, want it to wrap errNotFound", err)
		}
	})

	t.Run("returns recipients ordered by created_at with their fields", func(t *testing.T) {
		truncate(t)
		msg := insertMessage(t, "order")
		contact := uuid.New()
		late := insertRecipient(t, msg, "+358400000001", "failed", base, nil)
		early := insertRecipient(t, msg, "+358400000002", "sent", base, nil)
		setRecipientCreatedAt(t, late, base.Add(time.Minute))
		setRecipientCreatedAt(t, early, base)
		sentAt := base.Add(time.Second)
		_, err := testPool.Exec(ctx, `UPDATE message_recipients SET contact_id = $2, attempts = 2, sent_at = $3 WHERE id = $1`, early, contact, sentAt)
		if err != nil {
			t.Fatalf("update early: %v", err)
		}
		_, err = testPool.Exec(ctx, `UPDATE message_recipients SET error_message = 'boom' WHERE id = $1`, late)
		if err != nil {
			t.Fatalf("update late: %v", err)
		}

		got, err := testRepo.getMessage(ctx, msg)
		if err != nil {
			t.Fatalf("getMessage: %v", err)
		}

		if got.ID != msg || got.SenderID != uuid.MustParse(seedSenderID) {
			t.Errorf("id/sender = %s/%s, want %s/%s", got.ID, got.SenderID, msg, seedSenderID)
		}
		if len(got.Recipients) != 2 {
			t.Fatalf("got %d recipients, want 2: %+v", len(got.Recipients), got.Recipients)
		}
		first, second := got.Recipients[0], got.Recipients[1]
		if first.Status != "sent" || first.Attempts != 2 {
			t.Errorf("first = status %q attempts %d, want sent 2", first.Status, first.Attempts)
		}
		if first.ContactID != contact {
			t.Errorf("first ContactID = %s, want %s", first.ContactID, contact)
		}
		requireTimeEqual(t, "first SentAt", first.SentAt, sentAt)
		if first.ErrorMessage != "" {
			t.Errorf("first ErrorMessage = %q, want empty for a NULL error_message", first.ErrorMessage)
		}
		if second.Status != "failed" || second.Attempts != 0 {
			t.Errorf("second = status %q attempts %d, want failed 0", second.Status, second.Attempts)
		}
		if second.ContactID != uuid.Nil {
			t.Errorf("second ContactID = %s, want uuid.Nil for a NULL contact_id", second.ContactID)
		}
		requireNull(t, "second SentAt", second.SentAt)
		if second.ErrorMessage != "boom" {
			t.Errorf("second ErrorMessage = %q, want %q", second.ErrorMessage, "boom")
		}
	})

	t.Run("returns an empty, non-nil recipient list for a message without recipients", func(t *testing.T) {
		truncate(t)
		msg := insertMessage(t, "no recipients")

		got, err := testRepo.getMessage(ctx, msg)
		if err != nil {
			t.Fatalf("getMessage: %v", err)
		}

		if got.Recipients == nil {
			t.Error("Recipients = nil, want an empty slice so JSON encodes []")
		}
		if len(got.Recipients) != 0 {
			t.Errorf("got %d recipients, want 0", len(got.Recipients))
		}
	})

	t.Run("orders recipients by created_at, whatever their ids are", func(t *testing.T) {
		truncate(t)
		msg := insertMessage(t, "order")
		// Random ids, so five rows in the wrong order make an accidental pass unlikely.
		numbers := make(map[int]string)
		for i := 4; i >= 0; i-- {
			number := fmt.Sprintf("+35840000000%d", i)
			id := insertRecipient(t, msg, number, "pending", base, nil)
			setRecipientCreatedAt(t, id, base.Add(time.Duration(i)*time.Minute))
			numbers[i] = number
		}
		// The view has no number, so mark each row with its attempts count instead.
		for i := 0; i < 5; i++ {
			_, err := testPool.Exec(ctx, `UPDATE message_recipients SET attempts = $1 WHERE phone_number = $2`, i, numbers[i])
			if err != nil {
				t.Fatalf("set attempts: %v", err)
			}
		}

		got, err := testRepo.getMessage(ctx, msg)
		if err != nil {
			t.Fatalf("getMessage: %v", err)
		}

		if len(got.Recipients) != 5 {
			t.Fatalf("got %d recipients, want 5", len(got.Recipients))
		}
		for i, r := range got.Recipients {
			if r.Attempts != i {
				t.Fatalf("recipient %d has attempts %d, want %d (oldest first)", i, r.Attempts, i)
			}
		}
	})
}
