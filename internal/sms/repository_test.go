package sms

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

/* HELPERS */

// validMessage returns a message that passes checkNewMessage, so that a test
// case can break exactly one rule.
func validMessage() newMessage {
	return newMessage{
		SenderID: uuid.New(),
		Body:     "hello",
		Recipients: []newRecipient{
			{ContactID: uuid.New(), Number: "+358400000001", Status: statusPending},
		},
	}
}

// addRecipient returns a change that adds one more recipient to a message.
func addRecipient(r newRecipient) func(m *newMessage) {
	return func(m *newMessage) {
		m.Recipients = append(m.Recipients, r)
	}
}

/* TESTS */

func TestCheckNewMessage(t *testing.T) {
	now := time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)

	t.Run("rejects a zero time", func(t *testing.T) {
		err := checkNewMessage(validMessage(), time.Time{})

		if err == nil || !strings.Contains(err.Error(), "zero time") {
			t.Errorf("err = %v, want it to mention %q", err, "zero time")
		}
	})

	// Every rule returns a plain error, so the text is what tells which rule fired.
	rejected := []struct {
		name    string
		change  func(m *newMessage)
		wantErr string
	}{
		{
			name:    "an empty body",
			change:  func(m *newMessage) { m.Body = "" },
			wantErr: "empty body",
		},
		{
			name:    "no recipients",
			change:  func(m *newMessage) { m.Recipients = nil },
			wantErr: "no recipients",
		},
		{
			name:    "a recipient without a contact",
			change:  addRecipient(newRecipient{Number: "+358400000002", Status: statusPending}),
			wantErr: "no contact",
		},
		{
			name:    "a pending recipient without a number",
			change:  addRecipient(newRecipient{ContactID: uuid.New(), Status: statusPending}),
			wantErr: "pending without a number",
		},
		{
			name:    "a pending recipient with an error message",
			change:  addRecipient(newRecipient{ContactID: uuid.New(), Number: "+358400000002", Status: statusPending, ErrorMessage: "boom"}),
			wantErr: "pending with an error message",
		},
		{
			name:    "two pending recipients with the same number",
			change:  addRecipient(newRecipient{ContactID: uuid.New(), Number: "+358400000001", Status: statusPending}),
			wantErr: "already pending",
		},
		{
			name:    "a failed recipient without an error message",
			change:  addRecipient(newRecipient{ContactID: uuid.New(), Status: statusFailed}),
			wantErr: "failed without an error message",
		},
		{
			name:    "a status other than pending or failed",
			change:  addRecipient(newRecipient{ContactID: uuid.New(), Number: "+358400000002", Status: statusSent}),
			wantErr: `status "sent"`,
		},
		{
			name: "only failed recipients",
			change: func(m *newMessage) {
				m.Recipients = []newRecipient{{ContactID: uuid.New(), Status: statusFailed, ErrorMessage: "invalid number"}}
			},
			wantErr: "no pending recipient",
		},
	}

	for _, tc := range rejected {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			m := validMessage()
			tc.change(&m)

			err := checkNewMessage(m, now)

			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("err = %v, want it to mention %q", err, tc.wantErr)
			}
		})
	}

	accepted := []struct {
		name   string
		change func(m *newMessage)
	}{
		{
			name:   "one pending recipient",
			change: func(m *newMessage) {},
		},
		{
			name:   "a pending and a failed recipient",
			change: addRecipient(newRecipient{ContactID: uuid.New(), Number: "+358400000002", Status: statusFailed, ErrorMessage: "destination not allowed"}),
		},
		{
			name:   "a failed recipient with the number of a pending one",
			change: addRecipient(newRecipient{ContactID: uuid.New(), Number: "+358400000001", Status: statusFailed, ErrorMessage: "destination not allowed"}),
		},
		{
			name:   "a failed recipient without a number",
			change: addRecipient(newRecipient{ContactID: uuid.New(), Status: statusFailed, ErrorMessage: "invalid number"}),
		},
	}

	for _, tc := range accepted {
		t.Run("accepts "+tc.name, func(t *testing.T) {
			m := validMessage()
			tc.change(&m)

			err := checkNewMessage(m, now)

			if err != nil {
				t.Errorf("err = %v, want nil", err)
			}
		})
	}
}

func TestRepositoryRefusesBadInput(t *testing.T) {
	// No pool on purpose: a guard that lets its input through reaches the database
	// and panics.
	repo := &PGXRepository{}
	ctx := context.Background()
	id := uuid.New()
	now := time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)

	emptyBody := validMessage()
	emptyBody.Body = ""

	refused := []struct {
		name string
		call func() error
	}{
		{
			name: "claimNext with a zero time",
			call: func() error {
				_, err := repo.claimNext(ctx, time.Time{})
				return err
			},
		},
		{
			name: "markSent with a zero time",
			call: func() error { return repo.markSent(ctx, id, time.Time{}, "twilio", "SM1") },
		},
		{
			name: "markSent with an empty provider name",
			call: func() error { return repo.markSent(ctx, id, now, "", "SM1") },
		},
		{
			name: "markRetry with a zero retry time",
			call: func() error { return repo.markRetry(ctx, id, time.Time{}, "provider busy") },
		},
		{
			name: "markRetry with an empty reason",
			call: func() error { return repo.markRetry(ctx, id, now, "") },
		},
		{
			name: "markFailed with an empty reason",
			call: func() error { return repo.markFailed(ctx, id, "") },
		},
		{
			name: "createMessage with an invalid message",
			call: func() error {
				_, err := repo.createMessage(ctx, emptyBody, now)
				return err
			},
		},
	}

	for _, tc := range refused {
		t.Run("refuses "+tc.name, func(t *testing.T) {
			err := tc.call()

			if !errors.Is(err, errInvalidInput) {
				t.Errorf("err = %v, want it to wrap errInvalidInput", err)
			}
		})
	}
}

func TestMissing(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()

	t.Run("lists what was not found in request order, each ID once", func(t *testing.T) {
		got := missing([]uuid.UUID{c, b, a, b}, []uuid.UUID{a})

		want := []uuid.UUID{c, b}
		if !slices.Equal(got, want) {
			t.Errorf("missing = %v, want %v", got, want)
		}
	})

	t.Run("returns an empty, non-nil slice when nothing is missing", func(t *testing.T) {
		got := missing([]uuid.UUID{a}, []uuid.UUID{a})

		// nil would be encoded as null instead of [] in the JSON response.
		if got == nil || len(got) != 0 {
			t.Errorf("missing = %#v, want an empty non-nil slice", got)
		}
	})
}
