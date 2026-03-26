package group

import (
	"aurelian/internal/logging"
	"context"
	"time"

	"github.com/google/uuid"
)

type service interface {
	createGroup(ctx context.Context) error
	listGroup(ctx context.Context) (Group, error)
	findGroup(ctx context.Context) error
	deleteGroup(ctx context.Context) error
	updateGroup(ctx context.Context) error
}

type srv struct {
	logger logging.Logger
} // i love go naming convs

type Sender struct {
	ID         uuid.UUID
	Name       string
	Number     string // not sure
	Secret     string // dont know how implementing yet
	Created_at time.Time
} // not here, placeholder

type Group struct {
	ID         uuid.UUID
	Sender_ID  uuid.UUID
	Name       string
	Created_at time.Time
}

type Contact struct {
	ID         uuid.UUID
	Name       string
	Number     string
	Created_at time.Time
}

type GroupContacts struct {
	GroupID    uuid.UUID
	ContactID  uuid.UUID
	Created_at time.Time
}

func NewService(l logging.Logger) service {
	return &srv{
		logger: l,
	}
}

func (s *srv) createGroup(ctx context.Context) error {
	return nil
}

func (s *srv) listGroup(ctx context.Context) (Group, error) {
	return Group{}, nil
}

func (s *srv) findGroup(ctx context.Context) error {
	return nil
}

func (s *srv) deleteGroup(ctx context.Context) error {
	return nil
}

func (s *srv) updateGroup(ctx context.Context) error {
	return nil
}
