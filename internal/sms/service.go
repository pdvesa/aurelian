package sms

import (
	"context"
	"time"

	"github.com/google/uuid"
)

type GroupMessage struct {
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
} // these dont have to be separate, could be nullable numbers in one message

type MessageOut struct {
	ID            uuid.UUID
	GroupMsgID    uuid.UUID
	ContacMsgtID  uuid.UUID
	Number        string
	Status        string
	ProviderMsgID string
	Sent_at       time.Time // maybe
	Created_at    time.Time
} // i dont know if this is needed, alot duplication
// holding place here
type SMSMessage struct {
	Number    string
	Message   string
	ActualLen string // sms encoding causes messages not be strlen this info needs to reside somewhere, maybe not here
} // go doesnt do getter setters idiomatiaclly? i export struct and assing there in other packages? do struct vars need to be exported, well see...

type service interface {
	sendSMS(ctx context.Context, sms SMSMessage) (JSONResponse, error)
} // what do we actually return from external api? we will get json and http... we return status and error and let handler handle?
// or we make struct and return it because we will ahve json payloadm like we could make generic json retunr struct...
// at least the handle has to be implementation indiffirent (already is) but i guess service can be hard implementation of the spcific api
// i dont think i need to do some interface return beacue basically everything returns body and status also would be retarded
type srv struct {
	// anything???
}

func (s *srv) sendSMS(ctx context.Context, sms SMSMessage) (JSONResponse, error)
