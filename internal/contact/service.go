package contact

import (
	"aurelian/internal/logging"
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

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

var e164Re = regexp.MustCompile(`^\+[1-9][0-9]{1,14}$`)

// validate normalizes the request in place, then checks it (D05).
func (r *CreateContactRequest) validate() error {
	return validateContact(&r.Name, &r.Number)
}

// validate normalizes the request in place, then checks it (D05).
func (r *UpdateContactRequest) validate() error {
	return validateContact(&r.Name, &r.Number)
}

func validateContact(name, number *string) error {
	*name = strings.TrimSpace(*name)
	if *name == "" {
		return fmt.Errorf("%w: name: empty", ErrInvalidRequest)
	}
	if utf8.RuneCountInString(*name) > MaxUsernameLength {
		return fmt.Errorf("%w: name: too long", ErrInvalidRequest)
	}
	if strings.ContainsFunc(*name, unicode.IsControl) {
		return fmt.Errorf("%w: name: control character", ErrInvalidRequest)
	}

	n, err := normalizeNumber(*number)
	if err != nil {
		return err
	}
	*number = n

	return nil
}

// normalizeNumber strips formatting characters and requires E.164.
func normalizeNumber(s string) (string, error) {
	s = strings.NewReplacer(" ", "", "-", "", ".", "", "(", "", ")", "").Replace(s)
	if strings.HasPrefix(s, "00") {
		s = "+" + s[2:]
	}
	if !e164Re.MatchString(s) {
		return "", fmt.Errorf("%w: number: not E.164", ErrInvalidRequest)
	}

	return s, nil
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
	s.log.Debug("create contact request", "req", req)

	err := req.validate()
	if err != nil {
		return Contact{}, err
	}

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
	s.log.Debug("update contact request", "req", req)

	err := req.validate()
	if err != nil {
		return Contact{}, err
	}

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
