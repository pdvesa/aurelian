package contact

import (
	"errors"
	"testing"

	"aurelian/internal/validate"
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

// requireFields checks that the request fields hold the given name and number.
func requireFields(t *testing.T, gotName, gotNumber, wantName, wantNumber string) {
	t.Helper()
	if gotName != wantName || gotNumber != wantNumber {
		t.Errorf("fields: got %q %q, want %q %q", gotName, gotNumber, wantName, wantNumber)
	}
}

func TestCreateContactRequestValidate(t *testing.T) {
	t.Run("success writes the trimmed name and the E.164 number back", func(t *testing.T) {
		r := CreateContactRequest{Name: "  Bob  ", Number: "+358 40 123-4567"}
		if err := r.validate(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		requireFields(t, r.Name, r.Number, "Bob", "+358401234567")
	})
	t.Run("bad name wraps both sentinels and leaves the fields unchanged", func(t *testing.T) {
		r := CreateContactRequest{Name: "  ", Number: "+358401234567"}
		requireInvalid(t, r.validate(), validate.ErrNameEmpty)
		requireFields(t, r.Name, r.Number, "  ", "+358401234567")
	})
	t.Run("bad number wraps both sentinels and leaves the fields unchanged", func(t *testing.T) {
		r := CreateContactRequest{Name: " Bob ", Number: "040 123 4567"}
		requireInvalid(t, r.validate(), validate.ErrNumberNotE164)
		requireFields(t, r.Name, r.Number, " Bob ", "040 123 4567")
	})
	t.Run("number with parentheses wraps both sentinels and leaves the fields unchanged", func(t *testing.T) {
		r := CreateContactRequest{Name: " Bob ", Number: "+358 40 123 (0) 4567"}
		requireInvalid(t, r.validate(), validate.ErrNumberNotE164)
		requireFields(t, r.Name, r.Number, " Bob ", "+358 40 123 (0) 4567")
	})
}

func TestUpdateContactRequestValidate(t *testing.T) {
	t.Run("success writes the trimmed name and the E.164 number back", func(t *testing.T) {
		r := UpdateContactRequest{Name: "  Bob  ", Number: "+358 40 123-4567"}
		if err := r.validate(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		requireFields(t, r.Name, r.Number, "Bob", "+358401234567")
	})
	t.Run("bad name wraps both sentinels and leaves the fields unchanged", func(t *testing.T) {
		r := UpdateContactRequest{Name: "  ", Number: "+358401234567"}
		requireInvalid(t, r.validate(), validate.ErrNameEmpty)
		requireFields(t, r.Name, r.Number, "  ", "+358401234567")
	})
	t.Run("bad number wraps both sentinels and leaves the fields unchanged", func(t *testing.T) {
		r := UpdateContactRequest{Name: " Bob ", Number: "040 123 4567"}
		requireInvalid(t, r.validate(), validate.ErrNumberNotE164)
		requireFields(t, r.Name, r.Number, " Bob ", "040 123 4567")
	})
	t.Run("number with parentheses wraps both sentinels and leaves the fields unchanged", func(t *testing.T) {
		r := UpdateContactRequest{Name: " Bob ", Number: "+358 40 123 (0) 4567"}
		requireInvalid(t, r.validate(), validate.ErrNumberNotE164)
		requireFields(t, r.Name, r.Number, " Bob ", "+358 40 123 (0) 4567")
	})
}
