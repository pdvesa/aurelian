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

// change name and add errors to make func cleaner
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

	// could just remove this block to func
	recipients := make([]RecipientDTO, 0, len(contactIDs)+len(groupIDs))
	if len(contactIDs) > 0 {
		contacts, err := s.repo.getContactNumbers(ctx, contactIDs)
		if err != nil {
			return handleRepoError(err)
		}

		// i could just append the db structs and in dedup do this operation to save looping twice but eh
		for _, c := range contacts {
			recipients = append(recipients, RecipientDTO{
				RecipientID: uuid.Nil,
				ContactID:   c.ContactID,
				Number:      c.Number,
			})
		}
	}

	if len(groupIDs) > 0 {
		// actually not tracking group id anymore
		// maybe allowing both in same endpoint is a mistake :)()()
		groupContacts, err := s.repo.getGroupContactNumbers(ctx, groupIDs)
		if err != nil {
			return handleRepoError(err)
		}

		// i could just append the db structs and in dedup do this operation to save looping twice but eh
		for _, c := range groupContacts {
			recipients = append(recipients, RecipientDTO{
				RecipientID: uuid.Nil,
				ContactID:   c.ContactID,
				Number:      c.Number,
			})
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

				status := messageSent
				errMsg := ""
				err := s.gateway.sendSMS(gatewayCtx, r.Number, msg.Body)
				if err != nil {
					s.log.Error("sms send failed", "recipient_id", r.RecipientID, "err", err)
					status = messageFailed
					errMsg = err.Error()
					failed.Add(1)
				}

				updateCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
				defer cancel()
				// i think pgx might go insane with go generated timestamp instead of letting it do it
				// i could use pointer and have NULL in db for failed send
				// i guess renaming would be best, i think its okay to save attempted sending timestamp
				sentAt := time.Now().UTC()
				// could put everything in struct
				// also casting to string feels wrong :)()
				err = s.repo.updateRecipientStatus(updateCtx, r.RecipientID, string(status), errMsg, sentAt)
				if err != nil {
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
