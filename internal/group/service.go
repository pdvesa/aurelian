package group

import (
	"aurelian/internal/logging"
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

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

// validateName trims the name in place, then checks it.
func validateName(name *string) error {
	*name = strings.TrimSpace(*name)
	if *name == "" {
		return fmt.Errorf("%w: name: empty", ErrInvalidRequest)
	}
	if utf8.RuneCountInString(*name) > MaxUsernameLength {
		return fmt.Errorf("%w: name: too long", ErrInvalidRequest)
	}
	for _, c := range *name {
		if unicode.IsControl(c) {
			return fmt.Errorf("%w: name: control character", ErrInvalidRequest)
		}
	}
	return nil
}

// validate normalizes the request, then checks it.
func (r *CreateGroupRequest) validate() error {
	if err := validateName(&r.Name); err != nil {
		return err
	}
	if r.SenderID == uuid.Nil {
		return fmt.Errorf("%w: sender_id: missing", ErrInvalidRequest)
	}
	return nil
}

// validate normalizes the request, then checks it.
func (r *UpdateGroupRequest) validate() error {
	return validateName(&r.Name)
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

	err := req.validate()
	if err != nil {
		return Group{}, err
	}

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
	s.log.Debug("update group request", "req", req)

	err := req.validate()
	if err != nil {
		return Group{}, err
	}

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
