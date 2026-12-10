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

// validate normalizes the request in place, then checks it (D05).
func (r *CreateGroupRequest) validate() error {
	name, err := validateName(r.Name)
	if err != nil {
		return err
	}
	if r.SenderID == uuid.Nil {
		return fmt.Errorf("%w: sender_id: missing", ErrInvalidRequest)
	}
	r.Name = name
	return nil
}

// validate normalizes the request in place, then checks it (D05).
func (r *UpdateGroupRequest) validate() error {
	name, err := validateName(r.Name)
	if err != nil {
		return err
	}
	r.Name = name
	return nil
}

// validateName trims name, then checks it (D05). It returns the trimmed name.
func validateName(name string) (string, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return "", fmt.Errorf("%w: name: empty", ErrInvalidRequest)
	case utf8.RuneCountInString(name) > MaxUsernameLength:
		return "", fmt.Errorf("%w: name: too long", ErrInvalidRequest)
	case strings.ContainsFunc(name, unicode.IsControl):
		return "", fmt.Errorf("%w: name: control character", ErrInvalidRequest)
	case strings.ContainsFunc(name, isForbiddenNameRune):
		return "", fmt.Errorf("%w: name: forbidden character", ErrInvalidRequest)
	case !strings.ContainsFunc(name, isVisibleRune):
		return "", fmt.Errorf("%w: name: nothing visible", ErrInvalidRequest)
	}
	return name, nil
}

// isForbiddenNameRune reports whether r is a line or paragraph separator, a bidi
// override, embedding or isolate, or an invisible-spacing character. Control
// characters are rejected separately. ZWNJ, ZWJ, LRM and RLM are allowed because
// real names and emoji use them.
func isForbiddenNameRune(r rune) bool {
	switch {
	case unicode.In(r, unicode.Zl, unicode.Zp):
		return true
	case r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069:
		return true
	case r == 0x200B, r == 0x2060, r == 0xFEFF:
		return true
	}
	return false
}

// isVisibleRune reports whether r is neither whitespace nor a format (Cf) character.
func isVisibleRune(r rune) bool {
	return !unicode.IsSpace(r) && !unicode.Is(unicode.Cf, r)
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
