package sms

import (
	"aurelian/internal/logging"
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

type service interface {
	sendSMS(ctx context.Context, req sendSMSRequest) error
}

type svc struct {
	gateway smsGateway
	repo    repository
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

type recipientType string

const (
	recipientContacts recipientType = "contacts"
	recipientGroups   recipientType = "groups"
)

type recipient struct {
	Type recipientType `json:"type"`
	ID   uuid.UUID     `json:"id"`
}

// allows mixed senders against original plan
type sendSMSRequest struct {
	SenderID   uuid.UUID   `json:"sender_id"`
	Message    string      `json:"message"`
	Recipients []recipient `json:"recipient"`
}

func NewService(g smsGateway, r repository, l logging.Logger) service {
	if l == nil {
		panic("no nils please")
	} // could use default logger if nil
	return &svc{
		gateway: g,
		repo:    r,
		log:     l,
	}
}

// for empty rows we just log it and have debug function to show what were not found
// could change to send the not found IDs to client but that needs some adjustments
// like accepting the rest of the contacts and sending sms but simultaneously sending failed IDs back as json
func handleRepoError(err error) error {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return fmt.Errorf("%w: %v", ErrRequestTimeout, err)
	}
	return err
}

func deduplicateByPhone(recipients []RecipientDTO) []RecipientDTO {
	seen := make(map[string]struct{})
	unique := make([]RecipientDTO, 0, len(recipients))
	for _, r := range recipients {
		_, found := seen[r.Number]
		if !found {
			seen[r.Number] = struct{}{}
			unique = append(unique, r)
		}
	}

	return unique
}

// notes for me :)
// populate message entry
// map out numbers
// populate recipients
// bulk send, easier for me but harder for tracking statuses depending on gateway returns
// async send and track status and update db
// DONE

func (s *svc) sendSMS(ctx context.Context, req sendSMSRequest) error {
	// basic validation here or handler

	var groupIDs []uuid.UUID
	var contactIDs []uuid.UUID
	for _, r := range req.Recipients {
		switch r.Type {
		case recipientGroups:
			groupIDs = append(groupIDs, r.ID)
		case recipientContacts:
			contactIDs = append(contactIDs, r.ID)
		default:
			// this is way better error formatting style, check other packages for this improvement
			return fmt.Errorf("%w: unknown recipient type %q", ErrInvalidRequest, r.Type)
		}
	}

	// REMEMBER: tst diffirent ID comps, i think uuid package protects from absolute mayhem
	// could just remove this block to func
	recipients := make([]RecipientDTO, 0, len(contactIDs)+len(groupIDs))
	if len(contactIDs) > 0 {
		contacts, err := s.repo.getContacts(ctx, contactIDs)
		if err != nil {
			return handleRepoError(err)
		}

		// i could just append the db structs and in dedup do this operation to save some loops but eh
		seen := make(map[uuid.UUID]struct{}, len(contacts))
		for _, c := range contacts {
			seen[c.ContactID] = struct{}{}
			recipients = append(recipients, RecipientDTO{
				RecipientID: uuid.Nil,
				ContactID:   c.ContactID,
				Number:      c.Number,
			})
		}

		// this could also be done while in dedup loop, if it would be a real problem, these could be unified
		// change function name and pass it contact ids and it could do this in same loop, now we do basically same thing multiple times
		for _, id := range contactIDs {
			_, found := seen[id]
			if !found {
				s.log.Info("direct contact not found", "contact_id", id)
			}
		}
	}

	if len(groupIDs) > 0 {
		// actually not tracking group id anymore
		// maybe allowing both in same endpoint is a mistake :)()()
		groupContacts, err := s.repo.getGroupContacts(ctx, groupIDs)
		if err != nil {
			return handleRepoError(err)
		}

		// i could just append the db structs and in dedup do this operation to save looping twice but eh
		seen := make(map[uuid.UUID]struct{}, len(groupContacts))
		for _, c := range groupContacts {
			seen[c.ContactID] = struct{}{}
			recipients = append(recipients, RecipientDTO{
				RecipientID: uuid.Nil,
				ContactID:   c.ContactID,
				Number:      c.Number,
			})
		}

		// same as previosu loop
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

	// idk if in real world this overwrite would have any effect in anything, basically just rewrite the whole slice instead of removing dups from orig. i guess the performance would never be problem here.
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
		return handleRepoError(err)
	}

	// could make worker pool to main and consume the queue generated to db from here (or use in memory queue)
	// for more robust system the outside routine for reading should be done, currently if some reason program shuts down it wont start sending again even though db keeps records persistent
	// after this the errors will get logged and stored to the message also, request will be answered with 202
	go func() {
		var failed atomic.Uint64
		gatewayCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()

		limit := make(chan struct{}, gatewayLimit)
		var wg sync.WaitGroup

		for _, r := range recipients {
			limit <- struct{}{}
			wg.Add(1)
			go func(r RecipientDTO) {
				defer wg.Done()
				defer func() { <-limit }()

				s.log.Debug("sending to recipient", "recipient_id", r.RecipientID)
				// s.log.Info("sending to recipient", "recipient_id", r.RecipientID)

				status := messageSent
				errMsg := ""
				err := s.gateway.sendSMS(gatewayCtx, from, r.Number, msg.Body)
				if err != nil {
					s.log.Error("sms send failed", "recipient_id", r.RecipientID, "err", err)
					status = messageFailed
					errMsg = err.Error()
					failed.Add(1)
				}

				updateCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
				defer cancel()
				err = s.repo.updateRecipient(updateCtx, r.RecipientID, string(status), errMsg)
				if err != nil {
					// this should be fatal or critical
					s.log.Error("failed to update recipient status", "recipient_id", r.RecipientID, "err", err)
				}
			}(r)
		}

		wg.Wait()

		// REMEMBER: update message status here
		if failed.Load() > 0 {
			s.log.Info("failed deliveries", "cnt", failed.Load())
		}
	}()

	return nil
}
