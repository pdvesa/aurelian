package group

import (
	"errors"
	"strings"
	"testing"

	"aurelian/internal/validate"

	"github.com/google/uuid"
)

const distinctive = "zq9Xv-leak"

func TestCreateGroupRequestValidate(t *testing.T) {
	t.Run("success writes the trimmed name back", func(t *testing.T) {
		r := CreateGroupRequest{Name: "  Team ", SenderID: uuid.New()}
		if err := r.validate(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if r.Name != "Team" {
			t.Fatalf("name = %q, want Team", r.Name)
		}
	})
	t.Run("bad name wraps both sentinels and leaves the fields unchanged", func(t *testing.T) {
		r := CreateGroupRequest{Name: "  ", SenderID: uuid.New()}
		err := r.validate()
		if !errors.Is(err, ErrInvalidRequest) || !errors.Is(err, validate.ErrNameEmpty) {
			t.Fatalf("want ErrInvalidRequest and ErrNameEmpty, got %v", err)
		}
		if r.Name != "  " {
			t.Errorf("name changed to %q", r.Name)
		}
	})
	t.Run("nil sender is rejected and leaves the name unchanged", func(t *testing.T) {
		r := CreateGroupRequest{Name: " " + distinctive + " ", SenderID: uuid.Nil}
		err := r.validate()
		if !errors.Is(err, ErrInvalidRequest) {
			t.Fatalf("want ErrInvalidRequest, got %v", err)
		}
		if strings.Contains(err.Error(), distinctive) {
			t.Errorf("error leaks input: %q", err.Error())
		}
		if r.Name != " "+distinctive+" " {
			t.Errorf("name changed to %q", r.Name)
		}
	})
}

func TestUpdateGroupRequestValidate(t *testing.T) {
	t.Run("success writes the trimmed name back", func(t *testing.T) {
		r := UpdateGroupRequest{Name: " x "}
		if err := r.validate(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if r.Name != "x" {
			t.Fatalf("name = %q, want x", r.Name)
		}
	})
	t.Run("bad name wraps both sentinels and leaves the fields unchanged", func(t *testing.T) {
		r := UpdateGroupRequest{Name: "a\u200bb"}
		err := r.validate()
		if !errors.Is(err, ErrInvalidRequest) || !errors.Is(err, validate.ErrNameForbidden) {
			t.Fatalf("want ErrInvalidRequest and ErrNameForbidden, got %v", err)
		}
		if r.Name != "a\u200bb" {
			t.Errorf("name changed to %q", r.Name)
		}
	})
}
