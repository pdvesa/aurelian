//go:build integration

package sms

import (
	"aurelian/internal/logging"
	"aurelian/internal/testutil"
	"context"
	"errors"
	"flag"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	testPool *pgxpool.Pool
	testRepo repository
	debug    = flag.Bool("debug", false, "enable debug info")
)

// the seeded sender from migration 001; never truncate senders
var seedSender = uuid.MustParse("11111111-1111-1111-1111-111111111111")

func TestMain(m *testing.M) {
	flag.Parse()

	log := logging.NewSlogLogger(*debug)

	pool, err := testutil.NewTestPGXPool(log)
	if err != nil {
		// already printed the cause
		os.Exit(1)
	}
	testPool = pool
	testRepo = NewPGXRepository(pool, log)

	status := m.Run()

	testPool.Close()

	os.Exit(status)
}

/* HELPERS */

// truncate empties messages, which cascades to message_recipients.
func truncate(t *testing.T) {
	t.Helper()
	testutil.Truncate(t, testPool, "messages")
}

// newRecipient creates a message and one pending recipient, and returns the recipient's ID.
func newRecipient(t *testing.T) uuid.UUID {
	t.Helper()
	ctx := context.Background()

	msg, err := testRepo.createMessage(ctx, seedSender, "hello")
	if err != nil {
		t.Fatalf("createMessage: %v", err)
	}
	recs, err := testRepo.createRecipients(ctx, msg.ID, []RecipientDTO{{ContactID: uuid.New(), Number: "+15550002222"}})
	if err != nil {
		t.Fatalf("createRecipients: %v", err)
	}
	return recs[0].RecipientID
}

// recipientRow is the columns updateRecipient writes.
type recipientRow struct {
	status            string
	providerName      *string
	providerMessageID *string
	errorMessage      *string
	sentAt            *time.Time
}

// readRecipient loads one recipient row.
func readRecipient(t *testing.T, id uuid.UUID) recipientRow {
	t.Helper()
	var row recipientRow
	err := testPool.QueryRow(context.Background(),
		`SELECT status::text, provider_name, provider_message_id, error_message, sent_at
		 FROM message_recipients WHERE id = $1`, id,
	).Scan(&row.status, &row.providerName, &row.providerMessageID, &row.errorMessage, &row.sentAt)
	if err != nil {
		t.Fatalf("read recipient: %v", err)
	}
	return row
}

// text shows a nullable column as its quoted value, or NULL, so NULL and "" differ in failures.
func text(s *string) string {
	if s == nil {
		return "NULL"
	}
	return strconv.Quote(*s)
}

/* TESTS */

func TestUpdateRecipient(t *testing.T) {
	t.Run("sent stores status, provider name, message id and sent_at", func(t *testing.T) {
		truncate(t)
		id := newRecipient(t)

		err := testRepo.updateRecipient(context.Background(), id, "sent", "", "dryrun", "dryrun-abc")

		if err != nil {
			t.Fatalf("updateRecipient() error = %v", err)
		}
		row := readRecipient(t, id)
		if row.status != "sent" {
			t.Errorf("status = %q, want sent", row.status)
		}
		if row.providerName == nil || *row.providerName != "dryrun" {
			t.Errorf("provider_name = %s, want dryrun", text(row.providerName))
		}
		if row.providerMessageID == nil || *row.providerMessageID != "dryrun-abc" {
			t.Errorf("provider_message_id = %s, want dryrun-abc", text(row.providerMessageID))
		}
		if row.sentAt == nil {
			t.Error("sent_at is NULL, want it set")
		}
	})

	t.Run("failed with empty message id stores NULL message id and no sent_at", func(t *testing.T) {
		truncate(t)
		id := newRecipient(t)

		err := testRepo.updateRecipient(context.Background(), id, "failed", "provider said no", "dryrun", "")

		if err != nil {
			t.Fatalf("updateRecipient() error = %v", err)
		}
		row := readRecipient(t, id)
		if row.status != "failed" {
			t.Errorf("status = %q, want failed", row.status)
		}
		if row.providerName == nil || *row.providerName != "dryrun" {
			t.Errorf("provider_name = %s, want dryrun", text(row.providerName))
		}
		if row.providerMessageID != nil {
			t.Errorf("provider_message_id = %s, want NULL", text(row.providerMessageID))
		}
		if row.errorMessage == nil || *row.errorMessage != "provider said no" {
			t.Errorf("error_message = %s, want provider said no", text(row.errorMessage))
		}
		if row.sentAt != nil {
			t.Errorf("sent_at = %v, want NULL", row.sentAt)
		}
	})

	t.Run("unknown recipient returns an error wrapping pgx.ErrNoRows", func(t *testing.T) {
		truncate(t)

		err := testRepo.updateRecipient(context.Background(), uuid.New(), "sent", "", "dryrun", "dryrun-abc")

		if !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("updateRecipient() error = %v, want it to wrap pgx.ErrNoRows", err)
		}
	})
}
