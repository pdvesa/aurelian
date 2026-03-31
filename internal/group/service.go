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
} // could just have create, list etc...

type svc struct {
	repo repository
	log  logging.Logger
} // i love go naming convs

type CreateGroupRequest struct {
	SenderID uuid.UUID `json:"sender_id"`
	Name     string    `json:"name"`
}

type UpdateGroupRequest struct {
	Name string `json:"name"`
} // no sender id copy shenanigans

func NewService(r repository, l logging.Logger) service {
	if r == nil || l == nil {
		panic("no nils please")
	} // could use default logger if nil
	return &svc{
		repo: r,
		log:  l,
	}
}

func (s *svc) createGroup(ctx context.Context, req CreateGroupRequest) (Group, error) {
	s.log.Debug("create group request", "req", req)

	// nothing is parsed or trimmed checked so db will currently cut name if too long
	group, err := s.repo.createGroup(ctx, req) // check if we need to do any special escaping/input validation. eventually we will get funny emojis
	if err != nil {
		// here i guess internal works
		return group, err
	}

	s.log.Debug("create group return", "grp", group)

	return group, nil
} // could just return id here

func (s *svc) listGroup(ctx context.Context) ([]Group, error) {
	groups, err := s.repo.listGroup(ctx)
	if err != nil {
		// something
		return nil, err
	}

	s.log.Debug("list groups return", "grps", groups)

	return groups, nil
}

func (s *svc) findGroup(ctx context.Context, id uuid.UUID) (Group, error) {
	group, err := s.repo.findGroup(ctx, id)
	if err != nil {
		// something
		return group, err
	}

	s.log.Debug("find group return", "grp", group)

	return group, nil
}

func (s *svc) deleteGroup(ctx context.Context, id uuid.UUID) error {
	err := s.repo.deleteGroup(ctx, id)
	if err != nil {
		// something
		return err
	}

	return nil
}

func (s *svc) updateGroup(ctx context.Context, id uuid.UUID, req UpdateGroupRequest) (Group, error) {
	s.log.Debug("update group request", "req", req)

	group, err := s.repo.updateGroup(ctx, id, req)
	if err != nil {
		// something
		return group, err
	}

	s.log.Debug("update group return", "grp", group)

	return group, nil
}
