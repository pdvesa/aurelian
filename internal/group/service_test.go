package group

import (
	"errors"
	"testing"

	"aurelian/internal/validate"

	"github.com/google/uuid"
)

// requireInvalid checks that err wraps both ErrInvalidRequest and the validate sentinel.
func requireInvalid(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, ErrInvalidRequest) {
		t.Errorf("want ErrInvalidRequest, got %v", err)
	}
	if !errors.Is(err, want) {
		t.Errorf("want %v, got %v", want, err)
	}
}

// requireFields checks that the request field holds the given name.
func requireFields(t *testing.T, gotName, wantName string) {
	t.Helper()
	if gotName != wantName {
		t.Errorf("fields: got %q, want %q", gotName, wantName)
	}
}

func TestCreateGroupRequestValidate(t *testing.T) {
	t.Run("success writes the trimmed name back", func(t *testing.T) {
		r := CreateGroupRequest{Name: "  Team ", SenderID: uuid.New()}
		if err := r.validate(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		requireFields(t, r.Name, "Team")
	})
	t.Run("bad name wraps both sentinels and leaves the fields unchanged", func(t *testing.T) {
		r := CreateGroupRequest{Name: "  ", SenderID: uuid.New()}
		requireInvalid(t, r.validate(), validate.ErrNameEmpty)
		requireFields(t, r.Name, "  ")
	})
	t.Run("nil sender is rejected and leaves the name unchanged", func(t *testing.T) {
		r := CreateGroupRequest{Name: " Team ", SenderID: uuid.Nil}
		if err := r.validate(); !errors.Is(err, ErrInvalidRequest) {
			t.Errorf("want ErrInvalidRequest, got %v", err)
		}
		requireFields(t, r.Name, " Team ")
	})
}

func TestUpdateGroupRequestValidate(t *testing.T) {
	t.Run("success writes the trimmed name back", func(t *testing.T) {
		r := UpdateGroupRequest{Name: " x "}
		if err := r.validate(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		requireFields(t, r.Name, "x")
	})
	t.Run("bad name wraps both sentinels and leaves the fields unchanged", func(t *testing.T) {
		r := UpdateGroupRequest{Name: "a\u200bb"}
		requireInvalid(t, r.validate(), validate.ErrNameForbidden)
		requireFields(t, r.Name, "a\u200bb")
	})
}
