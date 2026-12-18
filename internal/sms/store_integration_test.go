//go:build integration

// Integration tests inside package sms: an exception to the rule that integration tests
// live in their own package (owner, 2026-12-18). The worker's SQL is in unexported methods,
// and testing it only through the worker or the API would hide races like SKIP LOCKED.
// HTTP tests of the API still go in package sms_test.
package sms

import (
	"aurelian/internal/logging"
	"aurelian/internal/testutil"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	testPool  *pgxpool.Pool
	testStore *Store
	debug     = flag.Bool("debug", false, "enable debug info")
)

// seedSenderID is the sender created by migration 001. Tests never truncate senders.
const seedSenderID = "11111111-1111-1111-1111-111111111111"

// base is the fixed clock of every test. The database default NOW() would not match
// the worker's clock (design section 12), so fixtures always set times explicitly.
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
	testStore = NewStore(pool)

	status := m.Run()

	testPool.Close()

	os.Exit(status)
}

/* HELPERS */

// truncate empties messages, which cascades to message_recipients. Never senders.
func truncate(t *testing.T) {
	t.Helper()
	testutil.Truncate(t, testPool, "messages")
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

func TestStoreClaimNext(t *testing.T) {
	t.Run("takes the oldest due recipient and marks it sending", func(t *testing.T) {
		truncate(t)
		msg := insertMessage(t, "hello there")
		insertRecipient(t, msg, "+358400000002", "pending", base.Add(-1*time.Minute), nil)
		oldest := insertRecipient(t, msg, "+358400000001", "pending", base.Add(-10*time.Minute), nil)

		got, err := testStore.claimNext(context.Background(), base)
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

		_, err := testStore.claimNext(context.Background(), base)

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
		got, err := testStore.claimNext(claimCtx, base)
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

	t.Run("does not claim a row twice", func(t *testing.T) {
		truncate(t)
		msg := insertMessage(t, "two rows")
		insertRecipient(t, msg, "+358400000001", "pending", base.Add(-10*time.Minute), nil)
		insertRecipient(t, msg, "+358400000002", "pending", base.Add(-5*time.Minute), nil)

		first, err := testStore.claimNext(context.Background(), base)
		if err != nil {
			t.Fatalf("first claimNext: %v", err)
		}
		second, err := testStore.claimNext(context.Background(), base)
		if err != nil {
			t.Fatalf("second claimNext: %v", err)
		}
		_, err = testStore.claimNext(context.Background(), base)

		if first.ID == second.ID {
			t.Errorf("both claims returned %s", first.ID)
		}
		if !errors.Is(err, errNotFound) {
			t.Errorf("third claimNext err = %v, want it to wrap errNotFound", err)
		}
	})
}

func TestStoreMarkSent(t *testing.T) {
	t.Run("stores the result and clears the claim", func(t *testing.T) {
		truncate(t)
		msg := insertMessage(t, "sent")
		id := insertSending(t, msg, base)
		sentAt := base.Add(2 * time.Second)

		err := testStore.markSent(context.Background(), id, sentAt, "twilio", "SM123")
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

	t.Run("stores an empty provider id as NULL", func(t *testing.T) {
		truncate(t)
		msg := insertMessage(t, "sent")
		id := insertSending(t, msg, base)

		err := testStore.markSent(context.Background(), id, base, "dryrun", "")
		if err != nil {
			t.Fatalf("markSent: %v", err)
		}

		row := readRecipient(t, id)
		requireText(t, "provider_name", row.ProviderName, "dryrun")
		requireNull(t, "provider_message_id", row.ProviderMessageID)
	})
}

func TestStoreMarkRetry(t *testing.T) {
	t.Run("puts the row back to pending for the new time", func(t *testing.T) {
		truncate(t)
		msg := insertMessage(t, "retry")
		id := insertSending(t, msg, base)
		next := base.Add(5 * time.Minute)

		err := testStore.markRetry(context.Background(), id, next, "provider busy")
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
		_, err = testStore.claimNext(context.Background(), next.Add(-time.Second))
		if !errors.Is(err, errNotFound) {
			t.Errorf("claimNext before the retry time: err = %v, want it to wrap errNotFound", err)
		}
		got, err := testStore.claimNext(context.Background(), next)
		if err != nil {
			t.Fatalf("claimNext at the retry time: %v", err)
		}
		if got.ID != id {
			t.Errorf("claimed id = %s, want %s", got.ID, id)
		}
	})
}

func TestStoreMarkFailed(t *testing.T) {
	t.Run("gives up on the row, stores the reason and clears the claim", func(t *testing.T) {
		truncate(t)
		msg := insertMessage(t, "fail")
		id := insertSending(t, msg, base)

		err := testStore.markFailed(context.Background(), id, "invalid number")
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
}

// A slow send can finish after failStale gave up on it. Its late result must not
// overwrite the row.
func TestStoreMarkIgnoresRowsNotSending(t *testing.T) {
	ctx := context.Background()
	marks := []struct {
		name string
		call func(id uuid.UUID) error
	}{
		{"markSent", func(id uuid.UUID) error { return testStore.markSent(ctx, id, base, "twilio", "SM1") }},
		{"markRetry", func(id uuid.UUID) error { return testStore.markRetry(ctx, id, base.Add(time.Hour), "later") }},
		{"markFailed", func(id uuid.UUID) error { return testStore.markFailed(ctx, id, "late failure") }},
	}
	// Rows are built per case: failed by failStale, and still pending.
	rows := []struct {
		name  string
		setup func(t *testing.T, msg uuid.UUID) uuid.UUID
	}{
		{"failed by failStale", func(t *testing.T, msg uuid.UUID) uuid.UUID {
			id := insertSending(t, msg, base.Add(-time.Hour))
			if n, err := testStore.failStale(ctx, base); err != nil || n != 1 {
				t.Fatalf("failStale = %d, %v, want 1, nil", n, err)
			}
			return id
		}},
		{"still pending", func(t *testing.T, msg uuid.UUID) uuid.UUID {
			return insertRecipient(t, msg, "+358400000001", "pending", base, nil)
		}},
	}

	for _, m := range marks {
		for _, r := range rows {
			t.Run(m.name+" on a row "+r.name+" returns not found and changes nothing", func(t *testing.T) {
				truncate(t)
				id := r.setup(t, insertMessage(t, "late"))
				before := readRecipient(t, id)

				err := m.call(id)

				if !errors.Is(err, errNotFound) {
					t.Errorf("err = %v, want it to wrap errNotFound", err)
				}
				if after := readRecipient(t, id); after.String() != before.String() {
					t.Errorf("row changed\n before: %s\n after:  %s", before, after)
				}
			})
		}
	}
}

func TestStoreFailStale(t *testing.T) {
	t.Run("fails only sending rows claimed before the cutoff", func(t *testing.T) {
		truncate(t)
		msg := insertMessage(t, "stale")
		cutoff := base
		atCutoff := insertSending(t, msg, cutoff)
		older := insertSending(t, msg, cutoff.Add(-time.Second))
		pending := insertRecipient(t, msg, "+358400000001", "pending", cutoff.Add(-time.Hour), nil)
		pendingBefore := readRecipient(t, pending)

		n, err := testStore.failStale(context.Background(), cutoff)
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
