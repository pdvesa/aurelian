package group

import (
	"aurelian/internal/logging"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// one problems is that we import pgx package here to differ some errors

type service interface {
	createGroup(ctx context.Context, req CreateGroupRequest) (Group, error)
	listGroup(ctx context.Context) ([]Group, error)
	findGroup(ctx context.Context, id uuid.UUID) (Group, error)
	deleteGroup(ctx context.Context, id uuid.UUID) error
	updateGroup(ctx context.Context, id uuid.UUID, req UpdateGroupRequest) (Group, error)

	// join table operations + naming
	addContact(ctx context.Context, groupID, contactID uuid.UUID) error
	removeContact(ctx context.Context, groupID, contactID uuid.UUID) error
	listContact(ctx context.Context, id uuid.UUID) ([]ContactDTO, error)
}

type svc struct {
	repo repository
	log  logging.Logger
}

type CreateGroupRequest struct {
	SenderID uuid.UUID `json:"sender_id"`
	Name     string    `json:"name"`
}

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
	// could blacklist names but EH
	req.Name = strings.TrimSpace(req.Name)

	// uuid gets checked at decoding
	group, err := s.repo.createGroup(ctx, req)
	if err != nil {

		// sender key check
		var pgxErr *pgconn.PgError
		if errors.As(err, &pgxErr) && pgxErr.Code == "23503" {
			return Group{}, fmt.Errorf("%w: %v", ErrInvalidRequest, err)
		}

		// could wrap all the most common ones
		if errors.Is(err, context.DeadlineExceeded) {
			return Group{}, fmt.Errorf("%w: %v", ErrRequestTimeout, err)
		}

		// dont know what return
		if errors.Is(err, context.Canceled) {
			return Group{}, fmt.Errorf("%w: %v", ErrRequestTimeout, err)
		}

		return Group{}, err
	}

	s.log.Debug("create group return", "grp", group)

	return group, nil
}

func (s *svc) listGroup(ctx context.Context) ([]Group, error) {
	groups, err := s.repo.listGroup(ctx)
	if err != nil {

		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("%w: %v", ErrRequestTimeout, err)
		}

		if errors.Is(err, context.Canceled) {
			return nil, fmt.Errorf("%w: %v", ErrRequestTimeout, err)
		}

		return nil, err
	}

	s.log.Debug("list groups return", "grps", groups)

	return groups, nil
}

func (s *svc) findGroup(ctx context.Context, id uuid.UUID) (Group, error) {
	group, err := s.repo.findGroup(ctx, id)
	if err != nil {

		if errors.Is(err, pgx.ErrNoRows) {
			return Group{}, fmt.Errorf("%w: %v", ErrGroupNotFound, err)
		}

		if errors.Is(err, context.DeadlineExceeded) {
			return Group{}, fmt.Errorf("%w: %v", ErrRequestTimeout, err)
		}

		if errors.Is(err, context.Canceled) {
			return Group{}, fmt.Errorf("%w: %v", ErrRequestTimeout, err)
		}

		return Group{}, err
	}

	s.log.Debug("find group return", "grp", group)

	return group, nil
}

func (s *svc) deleteGroup(ctx context.Context, id uuid.UUID) error {
	err := s.repo.deleteGroup(ctx, id)
	if err != nil {

		if errors.Is(err, pgx.ErrNoRows) {
			return ErrGroupNotFound
		}

		if errors.Is(err, context.DeadlineExceeded) {
			return ErrRequestTimeout
		}

		if errors.Is(err, context.Canceled) {
			return ErrRequestTimeout
		}

		return err
	}

	return nil
}

func (s *svc) updateGroup(ctx context.Context, id uuid.UUID, req UpdateGroupRequest) (Group, error) {
	s.log.Debug("update group request", "req", req)

	req.Name = strings.TrimSpace(req.Name)

	group, err := s.repo.updateGroup(ctx, id, req)
	if err != nil {

		if errors.Is(err, pgx.ErrNoRows) {
			return Group{}, fmt.Errorf("%w: %v", ErrGroupNotFound, err)
		}

		if errors.Is(err, context.DeadlineExceeded) {
			return Group{}, fmt.Errorf("%w: %v", ErrRequestTimeout, err)
		}

		if errors.Is(err, context.Canceled) {
			return Group{}, fmt.Errorf("%w: %v", ErrRequestTimeout, err)
		}

		return Group{}, err
	}

	s.log.Debug("update group return", "grp", group)

	return group, nil
}

func (s *svc) addContact(ctx context.Context, groupID, ContactID uuid.UUID) error {
	err := s.repo.addContact(ctx, groupID, ContactID)
	if err != nil {

		// same problem as in other package
		// decide if we check pgx errors here or return domain errors form repo layer
		// i dont think changing db is going to happen (thats why no sql driver interface)
		// still this layer "knows" maybe bit too much from dependency
		var pgxErr *pgconn.PgError
		if errors.As(err, &pgxErr) && pgxErr.Code == "23503" {
			return fmt.Errorf("%w: %v", ErrNonExisting, err)
		}

		// ON CONFLICT DO NOTHING in the repo returns ErrNoRows
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}

		if errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("%w: %v", ErrRequestTimeout, err)
		}

		if errors.Is(err, context.Canceled) {
			return fmt.Errorf("%w: %v", ErrRequestTimeout, err)
		}

		return err
	}

	return nil
}

func (s *svc) removeContact(ctx context.Context, groupID, ContactID uuid.UUID) error {
	err := s.repo.removeContact(ctx, groupID, ContactID)
	if err != nil {

		// not found
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: %v", ErrNonExisting, err)
		}

		if errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("%w: %v", ErrRequestTimeout, err)
		}

		if errors.Is(err, context.Canceled) {
			return fmt.Errorf("%w: %v", ErrRequestTimeout, err)
		}

		return err
	}

	return nil
}

func (s *svc) listContact(ctx context.Context, id uuid.UUID) ([]ContactDTO, error) {
	_, err := s.repo.findGroup(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("%w: %v", ErrGroupNotFound, err)
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("%w: %v", ErrRequestTimeout, err)
		}
		if errors.Is(err, context.Canceled) {
			return nil, fmt.Errorf("%w: %v", ErrRequestTimeout, err)
		}
		return nil, err
	}

	contacts, err := s.repo.listContact(ctx, id)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("%w: %v", ErrRequestTimeout, err)
		}
		if errors.Is(err, context.Canceled) {
			return nil, fmt.Errorf("%w: %v", ErrRequestTimeout, err)
		}
		return nil, err
	}

	s.log.Debug("list contacts per group return", "cnt", contacts)

	return contacts, nil
}
