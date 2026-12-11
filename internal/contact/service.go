package contact

import (
	"aurelian/internal/logging"
	"aurelian/internal/validate"
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

type service interface {
	createContact(ctx context.Context, req CreateContactRequest) (Contact, error)
	listContact(ctx context.Context) ([]Contact, error)
	findContact(ctx context.Context, id uuid.UUID) (Contact, error)
	deleteContact(ctx context.Context, id uuid.UUID) error
	updateContact(ctx context.Context, id uuid.UUID, req UpdateContactRequest) (Contact, error)

	// join table operations
	listGroup(ctx context.Context, id uuid.UUID) ([]GroupDTO, error)
}

type svc struct {
	repo repository
	log  logging.Logger
}

type CreateContactRequest struct {
	Name   string `json:"name"`
	Number string `json:"number"`
}

type UpdateContactRequest struct {
	Name   string `json:"name"`
	Number string `json:"number"`
}

// validate normalizes the request in place, then checks it (D05).
func (r *CreateContactRequest) validate() error {
	name, number, err := validateContact(r.Name, r.Number)
	if err != nil {
		return err
	}
	r.Name, r.Number = name, number
	return nil
}

// validate normalizes the request in place, then checks it (D05).
func (r *UpdateContactRequest) validate() error {
	name, number, err := validateContact(r.Name, r.Number)
	if err != nil {
		return err
	}
	r.Name, r.Number = name, number
	return nil
}

// validateContact returns the trimmed name and the E.164 number, or an error
// wrapping ErrInvalidRequest and the validate sentinel (D05).
func validateContact(name, number string) (string, string, error) {
	name, err := validate.Name(name)
	if err != nil {
		return "", "", fmt.Errorf("%w: %w", ErrInvalidRequest, err)
	}
	number, err = validate.PhoneNumber(number)
	if err != nil {
		return "", "", fmt.Errorf("%w: %w", ErrInvalidRequest, err)
	}
	return name, number, nil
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

func (s *svc) createContact(ctx context.Context, req CreateContactRequest) (Contact, error) {
	err := req.validate()
	if err != nil {
		return Contact{}, err
	}

	s.log.Debug("create contact request", "req", req)

	contact, err := s.repo.createContact(ctx, req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return Contact{}, fmt.Errorf("%w: %v", ErrRequestTimeout, err)
		}
		if errors.Is(err, context.Canceled) {
			return Contact{}, fmt.Errorf("%w: %v", ErrRequestTimeout, err)
		}
		return Contact{}, err
	}

	s.log.Debug("create contact return", "cnt", contact)

	return contact, nil
}

func (s *svc) listContact(ctx context.Context) ([]Contact, error) {
	contacts, err := s.repo.listContact(ctx)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("%w: %v", ErrRequestTimeout, err)
		}
		if errors.Is(err, context.Canceled) {
			return nil, fmt.Errorf("%w: %v", ErrRequestTimeout, err)
		}
		return nil, err
	}

	s.log.Debug("list contacts return", "cnt", contacts)

	return contacts, nil
}

func (s *svc) findContact(ctx context.Context, id uuid.UUID) (Contact, error) {
	contact, err := s.repo.findContact(ctx, id)
	if err != nil {
		if errors.Is(err, errNotFound) {
			return Contact{}, fmt.Errorf("%w: %v", ErrContactNotFound, err)
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return Contact{}, fmt.Errorf("%w: %v", ErrRequestTimeout, err)
		}
		if errors.Is(err, context.Canceled) {
			return Contact{}, fmt.Errorf("%w: %v", ErrRequestTimeout, err)
		}
		return Contact{}, err
	}

	s.log.Debug("find contact return", "cnt", contact)

	return contact, nil
}

func (s *svc) deleteContact(ctx context.Context, id uuid.UUID) error {
	err := s.repo.deleteContact(ctx, id)
	if err != nil {
		if errors.Is(err, errNotFound) {
			return fmt.Errorf("%w: %v", ErrContactNotFound, err)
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

func (s *svc) updateContact(ctx context.Context, id uuid.UUID, req UpdateContactRequest) (Contact, error) {
	err := req.validate()
	if err != nil {
		return Contact{}, err
	}

	s.log.Debug("update contact request", "req", req)

	contact, err := s.repo.updateContact(ctx, id, req)
	if err != nil {
		if errors.Is(err, errNotFound) {
			return Contact{}, fmt.Errorf("%w: %v", ErrContactNotFound, err)
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return Contact{}, fmt.Errorf("%w: %v", ErrRequestTimeout, err)
		}
		if errors.Is(err, context.Canceled) {
			return Contact{}, fmt.Errorf("%w: %v", ErrRequestTimeout, err)
		}
		return Contact{}, err
	}

	s.log.Debug("update contact return", "cnt", contact)

	return contact, nil
}

func (s *svc) listGroup(ctx context.Context, id uuid.UUID) ([]GroupDTO, error) {
	_, err := s.repo.findContact(ctx, id)
	if err != nil {
		if errors.Is(err, errNotFound) {
			return nil, fmt.Errorf("%w: %v", ErrContactNotFound, err)
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("%w: %v", ErrRequestTimeout, err)
		}
		if errors.Is(err, context.Canceled) {
			return nil, fmt.Errorf("%w: %v", ErrRequestTimeout, err)
		}
		return nil, err
	}

	groups, err := s.repo.listGroup(ctx, id)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("%w: %v", ErrRequestTimeout, err)
		}
		if errors.Is(err, context.Canceled) {
			return nil, fmt.Errorf("%w: %v", ErrRequestTimeout, err)
		}
		return nil, err
	}

	s.log.Debug("list groups per contact return", "grp", groups)

	return groups, nil
}
