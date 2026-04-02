package contact

import (
	"aurelian/internal/logging"
	"context"
	"errors"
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
	// listGroup(ctx context.Context, id uuid.UUID) ([]group.Group, error)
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
	req.Name = strings.TrimSpace(req.Name)
	req.Number = strings.TrimSpace(req.Number)

	contact, err := s.repo.createContact(ctx, req)
	if err != nil {
		// differ here errors from pgx, ctx etc... currently everything is so simple that pretty much all error from here are likely 500
		return Contact{}, err
	}

	s.log.Debug("create contact return", "cnt", contact)

	return contact, nil
}

func (s *svc) listContact(ctx context.Context) ([]Contact, error) {
	contacts, err := s.repo.listContact(ctx)
	if err != nil {
		// differ here errors from pgx, ctx etc... currently everything is so simple that pretty much all error from here are likely 500
		return nil, err
	}

	s.log.Debug("list contacts return", "cnt", contacts)

	return contacts, nil
}

func (s *svc) findContact(ctx context.Context, id uuid.UUID) (Contact, error) {
	contact, err := s.repo.findContact(ctx, id)
	if err != nil {
		// differ here errors from pgx, ctx etc...
		if errors.Is(err, pgx.ErrNoRows) {
			// i guess error wrapper is most pragmatic here
			return Contact{}, err
		}
		return Contact{}, err
	}

	s.log.Debug("find contact return", "cnt", contact)

	return contact, nil
}

func (s *svc) deleteContact(ctx context.Context, id uuid.UUID) error {
	err := s.repo.deleteContact(ctx, id)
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

func (s *svc) updateContact(ctx context.Context, id uuid.UUID, req UpdateContactRequest) (Contact, error) {
	s.log.Debug("update contact request", "req", req)

	req.Name = strings.TrimSpace(req.Name)
	req.Number = strings.TrimSpace(req.Number)

	contact, err := s.repo.updateContact(ctx, id, req)
	if err != nil {
		// differ here errors from pgx, ctx etc...
		if errors.Is(err, pgx.ErrNoRows) {
			// i guess error wrapper is most pragmatic here
			return Contact{}, err
		}
		return Contact{}, err
	}

	s.log.Debug("update contact return", "cnt", contact)

	return contact, nil
}

//func (s *svc) listGroup(ctx context.Context, id uuid.UUID) ([]group.Group, error) {
//	return nil, nil
//}
