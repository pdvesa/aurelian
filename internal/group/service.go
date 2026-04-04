package group

import (
	"aurelian/internal/logging"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type service interface {
	createGroup(ctx context.Context, req CreateGroupRequest) (Group, error)
	listGroup(ctx context.Context) ([]Group, error)
	findGroup(ctx context.Context, id uuid.UUID) (Group, error)
	deleteGroup(ctx context.Context, id uuid.UUID) error
	updateGroup(ctx context.Context, id uuid.UUID, req UpdateGroupRequest) (Group, error)
}

type svc struct {
	repo repository
	log  logging.Logger
}

type CreateGroupRequest struct {
	SenderID uuid.UUID `json:"sender_id"`
	Name     string    `json:"name"`
}

// no sender id copy shenanigans
type UpdateGroupRequest struct {
	Name string `json:"name"`
}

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

	// other input checks like mojis etc?
	req.Name = strings.TrimSpace(req.Name)

	// json decoding from uuid package should have verified everything
	group, err := s.repo.createGroup(ctx, req)
	if err != nil {
		// differ here errors from pgx, ctx etc... currently everything is so simple that pretty much all error from here are likely 500
		return Group{}, err
	}

	s.log.Debug("create group return", "grp", group)

	return group, nil
}

func (s *svc) listGroup(ctx context.Context) ([]Group, error) {
	groups, err := s.repo.listGroup(ctx)
	if err != nil {
		// differ here errors from pgx, ctx etc... currently everything is so simple that pretty much all error from here are likely 500
		return nil, err
	}

	s.log.Debug("list groups return", "grps", groups)

	return groups, nil
}

func (s *svc) findGroup(ctx context.Context, id uuid.UUID) (Group, error) {
	group, err := s.repo.findGroup(ctx, id)
	if err != nil {
		// differ here errors from pgx, ctx etc...
		if errors.Is(err, pgx.ErrNoRows) {
			// i guess error wrapper is most pragmatic here
			return Group{}, fmt.Errorf("failed to find group: %w", err)
		}
		return Group{}, err
	}

	s.log.Debug("find group return", "grp", group)

	return group, nil
}

func (s *svc) deleteGroup(ctx context.Context, id uuid.UUID) error {
	err := s.repo.deleteGroup(ctx, id)
	if err != nil {
		// differ here errors from pgx, ctx etc...
		if errors.Is(err, pgx.ErrNoRows) {
			// i guess error wrapper is most pragmatic here
			return err
		}
		return err
	}

	return nil
}

func (s *svc) updateGroup(ctx context.Context, id uuid.UUID, req UpdateGroupRequest) (Group, error) {
	s.log.Debug("update group request", "req", req)

	// other input checks like mojis etc?
	req.Name = strings.TrimSpace(req.Name)

	// json decoding from uuid package should have verified everything
	group, err := s.repo.updateGroup(ctx, id, req)
	if err != nil {
		// differ here errors from pgx, ctx etc...
		if errors.Is(err, pgx.ErrNoRows) {
			// i guess error wrapper is most pragmatic here
			return Group{}, err
		}
		return Group{}, err
	}

	s.log.Debug("update group return", "grp", group)

	return group, nil
}
