package sms

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// validMessage returns a fresh message that checkNewMessage accepts: one pending
// recipient. Each case changes only what it is about.
func validMessage() newMessage {
	return newMessage{
		SenderID: uuid.New(),
		Body:     "hello",
		Recipients: []newRecipient{
			{ContactID: uuid.New(), Number: "+358400000001", Status: statusPending},
		},
	}
}

// pendingRecipient and failedRecipient build recipients with a fresh contact.
func pendingRecipient(number string) newRecipient {
	return newRecipient{ContactID: uuid.New(), Number: number, Status: statusPending}
}

func failedRecipient(number, errorMessage string) newRecipient {
	return newRecipient{ContactID: uuid.New(), Number: number, Status: statusFailed, ErrorMessage: errorMessage}
}

func TestCheckNewMessage(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	// Each case keeps a valid pending recipient and breaks one rule, so removing
	// any one check fails its case.
	rejected := []struct {
		name  string
		now   time.Time
		build func() newMessage
	}{
		{
			name:  "zero now",
			now:   time.Time{},
			build: validMessage,
		},
		{
			name: "empty body",
			now:  now,
			build: func() newMessage {
				m := validMessage()
				m.Body = ""
				return m
			},
		},
		{
			name: "nil recipients",
			now:  now,
			build: func() newMessage {
				m := validMessage()
				m.Recipients = nil
				return m
			},
		},
		{
			name: "empty recipients",
			now:  now,
			build: func() newMessage {
				m := validMessage()
				m.Recipients = []newRecipient{}
				return m
			},
		},
		{
			name: "a recipient without a contact",
			now:  now,
			build: func() newMessage {
				m := validMessage()
				m.Recipients[0].ContactID = uuid.Nil
				return m
			},
		},
		{
			name: "a pending recipient with an empty number",
			now:  now,
			build: func() newMessage {
				m := validMessage()
				m.Recipients[0].Number = ""
				return m
			},
		},
		{
			name: "two pending recipients with the same number",
			now:  now,
			build: func() newMessage {
				m := validMessage()
				m.Recipients = []newRecipient{pendingRecipient("+358400000001"), pendingRecipient("+358400000001")}
				return m
			},
		},
		{
			name: "a failed recipient without an error message",
			now:  now,
			build: func() newMessage {
				m := validMessage()
				m.Recipients = append(m.Recipients, failedRecipient("+358400000002", ""))
				return m
			},
		},
		{
			name: "only failed recipients",
			now:  now,
			build: func() newMessage {
				m := validMessage()
				m.Recipients = []newRecipient{
					failedRecipient("+358400000001", "invalid number"),
					failedRecipient("+358400000002", "invalid number"),
				}
				return m
			},
		},
		{
			name: "a pending recipient with an error message",
			now:  now,
			build: func() newMessage {
				m := validMessage()
				m.Recipients[0].ErrorMessage = "invalid number"
				return m
			},
		},
		{
			name: "status sent",
			now:  now,
			build: func() newMessage {
				m := validMessage()
				m.Recipients = append(m.Recipients, newRecipient{ContactID: uuid.New(), Number: "+358400000002", Status: statusSent})
				return m
			},
		},
		{
			name: "status sending",
			now:  now,
			build: func() newMessage {
				m := validMessage()
				m.Recipients = append(m.Recipients, newRecipient{ContactID: uuid.New(), Number: "+358400000002", Status: statusSending})
				return m
			},
		},
		{
			name: "empty status",
			now:  now,
			build: func() newMessage {
				m := validMessage()
				m.Recipients = append(m.Recipients, newRecipient{ContactID: uuid.New(), Number: "+358400000002", Status: ""})
				return m
			},
		},
	}
	for _, tc := range rejected {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			err := checkNewMessage(tc.build(), tc.now)

			if err == nil {
				t.Errorf("checkNewMessage returned nil, want an error")
			}
		})
	}

	allowed := []struct {
		name  string
		build func() newMessage
	}{
		{name: "one pending recipient", build: validMessage},
		{
			name: "a failed recipient with an empty number and an error message, a contact without a number",
			build: func() newMessage {
				m := validMessage()
				m.Recipients = []newRecipient{
					failedRecipient("", "contact has no phone number"),
					pendingRecipient("+358400000009"),
				}
				return m
			},
		},
		{
			name: "two failed recipients with the same number, failed rows are never sent",
			build: func() newMessage {
				m := validMessage()
				m.Recipients = []newRecipient{
					failedRecipient("+358400000001", "invalid number"),
					failedRecipient("+358400000001", "invalid number"),
					pendingRecipient("+358400000009"),
				}
				return m
			},
		},
		{
			name: "one pending and one failed recipient with the same number",
			build: func() newMessage {
				m := validMessage()
				m.Recipients = []newRecipient{
					pendingRecipient("+358400000001"),
					failedRecipient("+358400000001", "invalid number"),
				}
				return m
			},
		},
	}
	for _, tc := range allowed {
		t.Run("allows "+tc.name, func(t *testing.T) {
			err := checkNewMessage(tc.build(), now)

			if err != nil {
				t.Errorf("checkNewMessage returned %v, want nil", err)
			}
		})
	}

	t.Run("names the recipient by index, never by its number", func(t *testing.T) {
		const number = "+358401234567"
		m := validMessage()
		m.Body = "secret body text"
		m.Recipients = []newRecipient{pendingRecipient(number), pendingRecipient(number)}

		err := checkNewMessage(m, now)

		if err == nil {
			t.Fatal("checkNewMessage returned nil, want an error")
		}
		if !strings.Contains(err.Error(), "recipient 1") {
			t.Errorf("error %q does not name recipient 1", err)
		}
		if strings.Contains(err.Error(), number) {
			t.Errorf("error %q contains the phone number, errors get logged", err)
		}
		if strings.Contains(err.Error(), m.Body) {
			t.Errorf("error %q contains the body, errors get logged", err)
		}
	})
}
