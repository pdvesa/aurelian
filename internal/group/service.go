package group

import (
	"aurelian/internal/logging"
	"context"
	"time"

	"github.com/google/uuid"
)

type service interface {
	createGroup(ctx context.Context, r CreateGroupRequest) (Group, error)
	listGroup(ctx context.Context) ([]Group, error)
	findGroup(ctx context.Context, id uuid.UUID) (Group, error)
	deleteGroup(ctx context.Context, id uuid.UUID) error
	updateGroup(ctx context.Context, id uuid.UUID, req UpdateGroupRequest) (Group, error)
}

type srv struct {
	logger logging.Logger
} // i love go naming convs

type Group struct {
	ID        uuid.UUID
	SenderID  uuid.UUID
	Name      string
	CreatedAt time.Time
} // example, i dont know if these db structs should be somewhere else, i will need alot structs for gazillino requests

type CreateGroupRequest struct {
	SenderID uuid.UUID `json:"senderID"`
	Name     string    `json:"name"`
}

type UpdateGroupRequest struct {
	Name string `json:"name"`
} // no sender id copy shenanigans

func NewService(l logging.Logger) service {
	if l == nil {
		panic("i hate you")
	} // could use default logger if nil
	return &srv{
		logger: l,
	}
}

func (s *srv) createGroup(ctx context.Context, r CreateGroupRequest) (Group, error) {
	return Group{}, nil
}

func (s *srv) listGroup(ctx context.Context) ([]Group, error) {
	return []Group{}, nil
}

func (s *srv) findGroup(ctx context.Context, id uuid.UUID) (Group, error) {
	return Group{}, nil
}

func (s *srv) deleteGroup(ctx context.Context, id uuid.UUID) error {
	return nil
}

func (s *srv) updateGroup(ctx context.Context, id uuid.UUID, req UpdateGroupRequest) (Group, error) {
	return Group{}, nil
}
