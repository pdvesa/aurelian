package sms

import (
	"aurelian/internal/logging"
	"context"

	"github.com/google/uuid"
)

type service interface {
	sendSMS(ctx context.Context, req sendSMSRequest) error
}

type smsGateway interface {
	sendSMS(ctx context.Context, id uuid.UUID) error // not sure yet
}

type svc struct {
	gateway smsGateway
	repo    repository
	log     logging.Logger
}

type smsRouter struct{}

type teliaGateway struct{}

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

func (s *svc) sendSMS(ctx context.Context, req sendSMSRequest) error {
	return nil
}

/*type GroupMessage struct {
	ID         uuid.UUID
	SenderID   uuid.UUID
	GroupID    uuid.UUID
	Message    string    // depends but i guess string is okay for sms
	Status     string    // could numerate, go doesnt have enums?
	Sent_at    time.Time // maybe
	Created_at time.Time
}
type DirectMessage struct {
	ID         uuid.UUID
	SenderID   uuid.UUID
	ContactID  uuid.UUID
	Message    string    // depends but i guess string is okay for sms
	Status     string    // could numerate, go doesnt have enums?
	Sent_at    time.Time // maybe
	Created_at time.Time
}

type MessageOut struct {
	ID            uuid.UUID
	GroupMsgID    uuid.UUID
	ContacMsgtID  uuid.UUID
	Number        string
	Status        string
	ProviderMsgID string
	Sent_at       time.Time // maybe
	Created_at    time.Time
}*/
