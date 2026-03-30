package group

import (
	"aurelian/internal/logging"
	"context"

	"github.com/google/uuid"
)

type service interface {
	createGroup(ctx context.Context, req CreateGroupRequest) (Group, error)
	listGroup(ctx context.Context) ([]Group, error)
	findGroup(ctx context.Context, id uuid.UUID) (Group, error)
	deleteGroup(ctx context.Context, id uuid.UUID) error
	updateGroup(ctx context.Context, id uuid.UUID, req UpdateGroupRequest) (Group, error)
} // could just have create, lsit etc...

type srv struct {
	repo   repository
	logger logging.Logger
} // i love go naming convs

type CreateGroupRequest struct {
	SenderID uuid.UUID `json:"senderID"`
	Name     string    `json:"name"`
}

type UpdateGroupRequest struct {
	Name string `json:"name"`
} // no sender id copy shenanigans

func NewService(r repository, l logging.Logger) service {
	if r == nil || l == nil {
		panic("no nils please")
	} // could use default logger if nil
	return &srv{
		repo:   r,
		logger: l,
	}
}

func (s *srv) createGroup(ctx context.Context, req CreateGroupRequest) (Group, error) {
	return s.repo.createGroup(ctx, req)
} // split request to strings? do something else than just pass it?

func (s *srv) listGroup(ctx context.Context) ([]Group, error) {
	return s.repo.listGroup(ctx)
}

func (s *srv) findGroup(ctx context.Context, id uuid.UUID) (Group, error) {
	return s.repo.findGroup(ctx, id)
}

func (s *srv) deleteGroup(ctx context.Context, id uuid.UUID) error {
	return s.repo.deleteGroup(ctx, id)
}

func (s *srv) updateGroup(ctx context.Context, id uuid.UUID, req UpdateGroupRequest) (Group, error) {
	return s.repo.updateGroup(ctx, id, req)
}
