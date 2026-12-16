package sms

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/google/uuid"
)

/* HELPERS */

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
type fakeGateway struct {
	result sendResult
	err    error

	mu   sync.Mutex
	sent []outboundSMS
}

func (g *fakeGateway) name() string { return "fake" }

func (g *fakeGateway) send(_ context.Context, msg outboundSMS) (sendResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.sent = append(g.sent, msg)
	if g.err != nil {
		return sendResult{}, g.err
	}
	return g.result, nil
}

/* TESTS */

func TestNewService(t *testing.T) {
	logger, _ := newDebugLogger()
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
	t.Run("stores sent status, provider name and message id when the gateway accepts", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			logger, _ := newDebugLogger()
			repo := &stubRepo{
				sender:   "+15550001111",
				contacts: []ContactDTO{{ContactID: uuid.New(), Number: "+15550002222"}},
			}
			gw := &fakeGateway{result: sendResult{ProviderMessageID: "prov-123"}}
			s := NewService(gw, repo, logger)
			req := SendSMSRequest{
				SenderID:   uuid.New(),
				Message:    "hello",
				Recipients: []SMSRecipient{{Type: recipientContacts, ID: repo.contacts[0].ContactID}},
			}

			err := s.sendSMS(context.Background(), req)
			synctest.Wait() // lets the send goroutine finish

			if err != nil {
				t.Fatalf("sendSMS() error = %v", err)
			}
			wantSent := outboundSMS{From: "+15550001111", To: "+15550002222", Body: "hello"}
			if len(gw.sent) != 1 || gw.sent[0] != wantSent {
				t.Fatalf("gateway got %+v, want [%+v]", gw.sent, wantSent)
			}
			if len(repo.updates) != 1 {
				t.Fatalf("got %d updates, want 1", len(repo.updates))
			}
			got := repo.updates[0]
			if got.status != "sent" || got.errMsg != "" || got.providerName != "fake" || got.providerMessageID != "prov-123" {
				t.Fatalf("update = %+v, want sent, no error, fake, prov-123", got)
			}
		})
	})

	t.Run("stores failed status, error text and no message id when the gateway fails", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			logger, _ := newDebugLogger()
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
			if got.status != "failed" || got.errMsg != "provider said no" || got.providerName != "fake" || got.providerMessageID != "" {
				t.Fatalf("update = %+v, want failed, provider said no, fake, empty id", got)
			}
		})
	})
}
