package group

import (
	"aurelian/internal/logging"
	"aurelian/internal/validate"
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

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

var _ service = (*svc)(nil)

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

// validate normalizes the request in place, then checks it (D05).
func (r *CreateGroupRequest) validate() error {
	name, err := validate.Name(r.Name)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidRequest, err)
	}
	// sender_id is checked in three places, all 400: the JSON decode rejects a
	// malformed UUID, this check a missing, null or zero UUID, and the foreign key
	// (createGroup) an unknown sender. The foreign key would also catch the zero
	// UUID; this check keeps the field explicitly required and skips the DB call.
	if r.SenderID == uuid.Nil {
		return fmt.Errorf("%w: sender_id: missing", ErrInvalidRequest)
	}
	r.Name = name
	return nil
}

// validate normalizes the request in place, then checks it (D05).
func (r *UpdateGroupRequest) validate() error {
	name, err := validate.Name(r.Name)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidRequest, err)
	}
	r.Name = name
	return nil
}

func NewService(r repository, l logging.Logger) *svc {
	if r == nil || l == nil {
		panic("no nils please")
	} // could use default logger if nil
	return &svc{
		repo: r,
		log:  l,
	}
}

func (s *svc) createGroup(ctx context.Context, req CreateGroupRequest) (Group, error) {
	err := req.validate()
	if err != nil {
		return Group{}, err
	}

	s.log.Debug("create group request", "req", req)

	group, err := s.repo.createGroup(ctx, req)
	if err != nil {
		// sender key check
		if errors.Is(err, errForeignKey) {
			return Group{}, fmt.Errorf("%w: %v", ErrInvalidRequest, err)
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return Group{}, fmt.Errorf("%w: %v", ErrRequestTimeout, err)
		}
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
		if errors.Is(err, errNotFound) {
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
		if errors.Is(err, errNotFound) {
			return fmt.Errorf("%w: %v", ErrGroupNotFound, err)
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

func (s *svc) updateGroup(ctx context.Context, id uuid.UUID, req UpdateGroupRequest) (Group, error) {
	err := req.validate()
	if err != nil {
		return Group{}, err
	}

	s.log.Debug("update group request", "req", req)

	group, err := s.repo.updateGroup(ctx, id, req)
	if err != nil {
		if errors.Is(err, errNotFound) {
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

// addContact adds a contact to a group. Duplicate membership is silently ignored.
// A foreign key violation from the repo means either the group or contact does not exist.
func (s *svc) addContact(ctx context.Context, groupID, contactID uuid.UUID) error {
	err := s.repo.addContact(ctx, groupID, contactID)
	if err != nil {
		if errors.Is(err, errForeignKey) {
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

func (s *svc) removeContact(ctx context.Context, groupID, contactID uuid.UUID) error {
	err := s.repo.removeContact(ctx, groupID, contactID)
	if err != nil {
		// not found
		if errors.Is(err, errNotFound) {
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
		if errors.Is(err, errNotFound) {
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
