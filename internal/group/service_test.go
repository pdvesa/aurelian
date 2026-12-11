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
	t.Run("nil sender", func(t *testing.T) {
		r := CreateGroupRequest{Name: distinctive, SenderID: uuid.Nil}
		err := r.validate()
		if !errors.Is(err, ErrInvalidRequest) {
			t.Fatalf("want ErrInvalidRequest, got %v", err)
		}
		if strings.Contains(err.Error(), distinctive) {
			t.Fatalf("error leaks input: %q", err.Error())
		}
	})
	t.Run("invalid name", func(t *testing.T) {
		r := CreateGroupRequest{Name: "  ", SenderID: uuid.New()}
		if err := r.validate(); !errors.Is(err, ErrInvalidRequest) {
			t.Fatalf("want ErrInvalidRequest, got %v", err)
		}
	})
	t.Run("valid trims in place", func(t *testing.T) {
		r := CreateGroupRequest{Name: "  Team ", SenderID: uuid.New()}
		if err := r.validate(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if r.Name != "Team" {
			t.Fatalf("name = %q, want Team", r.Name)
		}
	})
}

func TestUpdateGroupRequestValidate(t *testing.T) {
	r := UpdateGroupRequest{Name: " x "}
	if err := r.validate(); err != nil || r.Name != "x" {
		t.Fatalf("err=%v name=%q", err, r.Name)
	}
	r = UpdateGroupRequest{Name: " "}
	if err := r.validate(); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("want ErrInvalidRequest, got %v", err)
	}
}

func TestGroupValidateWrapsSentinels(t *testing.T) {
	t.Run("create bad name", func(t *testing.T) {
		r := CreateGroupRequest{Name: "  ", SenderID: uuid.New()}
		err := r.validate()
		if !errors.Is(err, ErrInvalidRequest) || !errors.Is(err, validate.ErrNameEmpty) {
			t.Fatalf("want ErrInvalidRequest and ErrNameEmpty, got %v", err)
		}
		if r.Name != "  " {
			t.Errorf("name changed to %q", r.Name)
		}
	})
	t.Run("create nil sender leaves name unchanged", func(t *testing.T) {
		r := CreateGroupRequest{Name: " Team ", SenderID: uuid.Nil}
		if err := r.validate(); !errors.Is(err, ErrInvalidRequest) {
			t.Fatalf("want ErrInvalidRequest, got %v", err)
		}
		if r.Name != " Team " {
			t.Errorf("name changed to %q", r.Name)
		}
	})
	t.Run("update bad name", func(t *testing.T) {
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
