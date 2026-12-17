package sms

import (
	"aurelian/internal/gateway"
	"bytes"
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/google/uuid"
)

/* HELPERS */

// newDebugLogger returns a logger that writes everything, Debug included, into a buffer.
func newDebugLogger() *slog.Logger {
	handler := slog.NewTextHandler(new(bytes.Buffer), &slog.HandlerOptions{Level: slog.LevelDebug})
	return slog.New(handler)
}

// updateCall is one recorded updateRecipient call.
type updateCall struct {
	id                uuid.UUID
	status, errMsg    string
	providerName      string
	providerMessageID string
}

// stubRepo returns canned data and records updateRecipient calls.
type stubRepo struct {
	contacts []ContactDTO
	sender   string

	mu      sync.Mutex
	created []RecipientDTO // recipients handed out by createRecipients
	updates []updateCall
}

func (r *stubRepo) getContacts(_ context.Context, _ []uuid.UUID) ([]ContactDTO, error) {
	return r.contacts, nil
}

func (r *stubRepo) getGroupContacts(_ context.Context, _ []uuid.UUID) ([]GroupContactDTO, error) {
	return nil, nil
}

func (r *stubRepo) createMessage(_ context.Context, senderID uuid.UUID, body string) (Message, error) {
	return Message{ID: uuid.New(), SenderID: senderID, Body: body}, nil
}

func (r *stubRepo) createRecipients(_ context.Context, _ uuid.UUID, recipients []RecipientDTO) ([]RecipientDTO, error) {
	out := make([]RecipientDTO, len(recipients))
	for i, rec := range recipients {
		rec.RecipientID = uuid.New()
		out[i] = rec
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.created = append(r.created, out...)
	return out, nil
}

func (r *stubRepo) updateRecipient(_ context.Context, id uuid.UUID, status, errMsg, providerName, providerMessageID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.updates = append(r.updates, updateCall{id, status, errMsg, providerName, providerMessageID})
	return nil
}

func (r *stubRepo) getSenderNumber(_ context.Context, _ uuid.UUID) (string, error) {
	return r.sender, nil
}

// fakeGateway records sent messages and fails when err is set.
// With idPrefix set, the message ID is idPrefix + the recipient's number, so it differs per recipient.
type fakeGateway struct {
	idPrefix string
	err      error

	mu   sync.Mutex
	sent []gateway.Message
}

func (g *fakeGateway) Name() string { return "fake" }

func (g *fakeGateway) Send(_ context.Context, msg gateway.Message) (gateway.Result, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.sent = append(g.sent, msg)
	if g.err != nil {
		return gateway.Result{}, g.err
	}
	return gateway.Result{ProviderMessageID: g.idPrefix + msg.To}, nil
}

/* TESTS */

func TestNewService(t *testing.T) {
	logger := newDebugLogger()
	repo := &stubRepo{}
	gw := &fakeGateway{}

	tests := []struct {
		name string
		make func()
	}{
		{"nil gateway", func() { NewService(nil, repo, logger) }},
		{"nil repository", func() { NewService(gw, nil, logger) }},
		{"nil logger", func() { NewService(gw, repo, nil) }},
	}
	for _, tt := range tests {
		t.Run("panics for "+tt.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("NewService did not panic")
				}
			}()
			tt.make()
		})
	}
}

func TestSendSMS(t *testing.T) {
	t.Run("stores sent status, provider name and message id for each recipient", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			logger := newDebugLogger()
			repo := &stubRepo{
				sender: "+15550001111",
				contacts: []ContactDTO{
					{ContactID: uuid.New(), Number: "+15550002222"},
					{ContactID: uuid.New(), Number: "+15550003333"},
				},
			}
			gw := &fakeGateway{idPrefix: "prov-"}
			s := NewService(gw, repo, logger)
			req := SendSMSRequest{
				SenderID: uuid.New(),
				Message:  "hello",
				Recipients: []SMSRecipient{
					{Type: recipientContacts, ID: repo.contacts[0].ContactID},
					{Type: recipientContacts, ID: repo.contacts[1].ContactID},
				},
			}

			err := s.sendSMS(context.Background(), req)
			synctest.Wait() // lets the send goroutines finish

			if err != nil {
				t.Fatalf("sendSMS() error = %v", err)
			}
			if len(gw.sent) != 2 {
				t.Fatalf("gateway got %d messages, want 2", len(gw.sent))
			}
			for _, m := range gw.sent {
				if m.From != "+15550001111" || m.Body != "hello" {
					t.Errorf("gateway got %+v, want from +15550001111 and body hello", m)
				}
			}
			if len(repo.created) != 2 || len(repo.updates) != 2 {
				t.Fatalf("got %d recipients and %d updates, want 2 and 2", len(repo.created), len(repo.updates))
			}
			// sends run in parallel, so look each recipient up instead of relying on order
			for _, rec := range repo.created {
				var got []updateCall
				for _, u := range repo.updates {
					if u.id == rec.RecipientID {
						got = append(got, u)
					}
				}
				if len(got) != 1 {
					t.Fatalf("recipient %s got %d updates, want 1", rec.Number, len(got))
				}
				u := got[0]
				if u.status != "sent" || u.errMsg != "" || u.providerName != "fake" || u.providerMessageID != "prov-"+rec.Number {
					t.Errorf("recipient %s update = %+v, want sent, no error, fake, prov-%s", rec.Number, u, rec.Number)
				}
			}
		})
	})

	t.Run("stores failed status, error text and no message id when the gateway fails", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			logger := newDebugLogger()
			repo := &stubRepo{
				sender:   "+15550001111",
				contacts: []ContactDTO{{ContactID: uuid.New(), Number: "+15550002222"}},
			}
			gw := &fakeGateway{err: errors.New("provider said no")}
			s := NewService(gw, repo, logger)
			req := SendSMSRequest{
				SenderID:   uuid.New(),
				Message:    "hello",
				Recipients: []SMSRecipient{{Type: recipientContacts, ID: repo.contacts[0].ContactID}},
			}

			err := s.sendSMS(context.Background(), req)
			synctest.Wait()

			if err != nil {
				t.Fatalf("sendSMS() error = %v", err)
			}
			if len(repo.updates) != 1 {
				t.Fatalf("got %d updates, want 1", len(repo.updates))
			}
			got := repo.updates[0]
			if got.id != repo.created[0].RecipientID {
				t.Errorf("update was for %s, want recipient %s", got.id, repo.created[0].RecipientID)
			}
			if got.status != "failed" || got.errMsg != "provider said no" || got.providerName != "fake" || got.providerMessageID != "" {
				t.Fatalf("update = %+v, want failed, provider said no, fake, empty id", got)
			}
		})
	})
}
