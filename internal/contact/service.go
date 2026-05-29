package contact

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

	// other input checks like mojis etc?
	// could blacklist names but EH
	// phone number has basically no checks as of now
	req.Name = strings.TrimSpace(req.Name)
	req.Number = strings.TrimSpace(req.Number)

	contact, err := s.repo.createContact(ctx, req)
	if err != nil {

		// could wrap all the most common ones
		if errors.Is(err, context.DeadlineExceeded) {
			return Contact{}, fmt.Errorf("%w: %v", ErrRequestTimeout, err)
		}

		// dont know what to return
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

		if errors.Is(err, pgx.ErrNoRows) {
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

		if errors.Is(err, pgx.ErrNoRows) {
			return ErrContactNotFound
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

func (s *svc) updateContact(ctx context.Context, id uuid.UUID, req UpdateContactRequest) (Contact, error) {
	s.log.Debug("update contact request", "req", req)

	req.Name = strings.TrimSpace(req.Name)
	req.Number = strings.TrimSpace(req.Number)

	contact, err := s.repo.updateContact(ctx, id, req)
	if err != nil {

		if errors.Is(err, pgx.ErrNoRows) {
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
		if errors.Is(err, pgx.ErrNoRows) {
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
