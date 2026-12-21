package sms

import (
	"aurelian/internal/gateway"
	"aurelian/internal/logging"
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type service interface {
	sendSMS(ctx context.Context, req SendSMSRequest) error
}

// smsGateway sends one message through one provider (D10). Name is stored with each recipient.
type smsGateway interface {
	Send(ctx context.Context, msg gateway.Message) (gateway.Result, error)
	Name() string
}

type svc struct {
	gateway smsGateway
	repo    legacyRepository
	log     logging.Logger
}

const (
	gatewayLimit int = 30
)

type messageStatus string

const (
	messagePending messageStatus = "pending"
	messageSent    messageStatus = "sent"
	messageFailed  messageStatus = "failed"
)

type RecipientType string

const (
	recipientContacts RecipientType = "contacts"
	recipientGroups   RecipientType = "groups"
)

// SMSRecipient is a single entry in the Recipients list of SendSMSRequest.
// Type must be "contacts" or "groups"; ID is the UUID of that resource.
type SMSRecipient struct {
	Type RecipientType `json:"type"`
	ID   uuid.UUID     `json:"id"`
}

// SendSMSRequest is the JSON body for POST /send_sms.
// Recipients may mix individual contacts and groups in the same request.
type SendSMSRequest struct {
	SenderID   uuid.UUID      `json:"sender_id"`
	Message    string         `json:"message"`
	Recipients []SMSRecipient `json:"recipient"`
}

func NewService(g smsGateway, r legacyRepository, l logging.Logger) service {
	if g == nil || r == nil || l == nil {
		panic("no nils please")
	}
	return &svc{
		gateway: g,
		repo:    r,
		log:     l,
	}
}

// handleRepoError maps context cancellation/timeout to ErrRequestTimeout.
// All other errors pass through unchanged so callers can handle them.
// Not-found cases are intentionally not mapped here — missing recipients are logged and skipped.
func handleRepoError(err error) error {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return fmt.Errorf("%w: %v", ErrRequestTimeout, err)
	}
	return err
}

// deduplicateByPhone removes entries with duplicate phone numbers, keeping the first occurrence.
// This prevents double-sends when a contact appears both directly and as a group member.
func deduplicateByPhone(recipients []LegacyRecipientDTO) []LegacyRecipientDTO {
	seen := make(map[string]struct{})
	unique := make([]LegacyRecipientDTO, 0, len(recipients))
	for _, r := range recipients {
		_, found := seen[r.Number]
		if !found {
			seen[r.Number] = struct{}{}
			unique = append(unique, r)
		}
	}

	return unique
}

// sendSMS resolves recipients, persists message + recipient rows, then dispatches sends asynchronously.
// It returns 202 immediately; the goroutine updates each recipient's status in the DB after the gateway responds.
// If the process crashes after returning, in-flight messages remain in "pending" state and are not retried automatically. This is the next todo after webhook.
func (s *svc) sendSMS(ctx context.Context, req SendSMSRequest) error {
	var groupIDs []uuid.UUID
	var contactIDs []uuid.UUID
	for _, r := range req.Recipients {
		switch r.Type {
		case recipientGroups:
			groupIDs = append(groupIDs, r.ID)
		case recipientContacts:
			contactIDs = append(contactIDs, r.ID)
		default:
			return fmt.Errorf("%w: unknown recipient type %q", ErrInvalidRequest, r.Type)
		}
	}

	// could just remove this block to func
	recipients := make([]LegacyRecipientDTO, 0, len(contactIDs)+len(groupIDs))
	if len(contactIDs) > 0 {
		contacts, err := s.repo.getContacts(ctx, contactIDs)
		if err != nil {
			return handleRepoError(err)
		}

		// i could just append the db structs and in dedup do this operation to save some loops but eh
		seen := make(map[uuid.UUID]struct{}, len(contacts))
		for _, c := range contacts {
			seen[c.ContactID] = struct{}{}
			recipients = append(recipients, LegacyRecipientDTO{
				RecipientID: uuid.Nil,
				ContactID:   c.ContactID,
				Number:      c.Number,
			})
		}

		// same loop again
		for _, id := range contactIDs {
			_, found := seen[id]
			if !found {
				s.log.Info("direct contact not found", "contact_id", id)
			}
		}
	}

	// note: group id is used for nothing in this version
	if len(groupIDs) > 0 {
		groupContacts, err := s.repo.getGroupContacts(ctx, groupIDs)
		if err != nil {
			return handleRepoError(err)
		}

		seen := make(map[uuid.UUID]struct{}, len(groupContacts))
		for _, c := range groupContacts {
			seen[c.ContactID] = struct{}{}
			recipients = append(recipients, LegacyRecipientDTO{
				RecipientID: uuid.Nil,
				ContactID:   c.ContactID,
				Number:      c.Number,
			})
		}

		// again doing loops
		for _, id := range groupIDs {
			_, found := seen[id]
			if !found {
				s.log.Info("contact not found from group", "contact_id", id)
			}
		}
	}

	//for db we need:
	//-message_id, this will be from generated db entry
	//-group_id, this is actually not necessery other than keeping track if it was group, idk
	//-contact_id
	//-phone_number

	// no idea if in real world this overwrite would have any effect, basically just rewrite the whole slice instead of removing dups from orig. i guess the performance would never be problem here.
	recipients = deduplicateByPhone(recipients)

	if len(recipients) == 0 {
		return fmt.Errorf("%w: no valid recipients", ErrInvalidRequest)
	}

	msg, err := s.repo.createMessage(ctx, req.SenderID, req.Message)
	if err != nil {
		return handleRepoError(err)
	}

	s.log.Debug("msg_count before creation", "msg_count", len(recipients))

	recipients, err = s.repo.createRecipients(ctx, msg.ID, recipients)
	if err != nil {
		return handleRepoError(err)
	}

	s.log.Debug("sending sms",
		"sender_id", req.SenderID,
		"msg_count", len(recipients),
		"msg_id", msg.ID,
		"msg_body", msg.Body)

	from, err := s.repo.getSenderNumber(ctx, req.SenderID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: %v", ErrSenderNotFound, err)
		}
		return handleRepoError(err)
	}

	// context.WithoutCancel keeps the goroutine alive after the HTTP response is sent.
	go func() {
		var failed atomic.Uint64
		gatewayCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()

		limit := make(chan struct{}, gatewayLimit)
		var wg sync.WaitGroup

		for _, r := range recipients {
			limit <- struct{}{}
			wg.Add(1)
			go func(r LegacyRecipientDTO) {
				defer wg.Done()
				defer func() { <-limit }()

				s.log.Debug("sending to recipient", "recipient_id", r.RecipientID)

				status := messageSent
				errMsg := ""
				res, err := s.gateway.Send(gatewayCtx, gateway.Message{From: from, To: r.Number, Body: msg.Body})
				if err != nil {
					s.log.Error("sms send failed", "recipient_id", r.RecipientID, "err", err)
					status = messageFailed
					errMsg = err.Error()
					failed.Add(1)
				}

				updateCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
				defer cancel()
				err = s.repo.updateRecipient(updateCtx, r.RecipientID, string(status), errMsg, s.gateway.Name(), res.ProviderMessageID)
				if err != nil {
					// this should be fatal or critical
					s.log.Error("failed to update recipient status", "recipient_id", r.RecipientID, "err", err)
				}
			}(r)
		}

		wg.Wait()

		// TODO: update messages.status to reflect aggregate outcome
		if failed.Load() > 0 {
			s.log.Info("failed deliveries", "cnt", failed.Load())
		}
	}()

	return nil
}

// Recipient and message statuses; the SQL keeps literals so the partial indexes match.
const (
	statusPending = "pending"
	statusSending = "sending"
	statusSent    = "sent"
	statusFailed  = "failed"
	statusPartial = "partial"
)

// deriveStatus is the message status from its recipients' statuses (design §8).
func deriveStatus(statuses []string) string {
	if len(statuses) == 0 {
		return statusFailed
	}
	sent := 0
	for _, st := range statuses {
		switch st {
		case statusPending, statusSending:
			return statusPending
		case statusSent:
			sent++
		case statusFailed:
			// Not sent. Any other value counts the same: D10 webhook statuses
			// (delivered/undelivered) must be added here.
		}
	}
	switch sent {
	case len(statuses):
		return statusSent
	case 0:
		return statusFailed
	default:
		return statusPartial
	}
}
