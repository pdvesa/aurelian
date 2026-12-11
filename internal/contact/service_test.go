package contact

import (
	"errors"
	"strings"
	"testing"

	"aurelian/internal/validate"
)

func TestValidateContactNumberError(t *testing.T) {
	_, _, err := validateContact("Bob", "040123456")
	if !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("got %v, want ErrInvalidRequest", err)
	}
	if strings.Contains(err.Error(), "040123456") {
		t.Errorf("error leaks input value: %q", err.Error())
	}
}

func TestRequestValidateWiring(t *testing.T) {
	// both request types share the same wiring, so run the same cases on each
	type validator interface{ validate() error }
	makers := map[string]func(name, number string) (validator, func() (string, string)){
		"create": func(name, number string) (validator, func() (string, string)) {
			r := &CreateContactRequest{Name: name, Number: number}
			return r, func() (string, string) { return r.Name, r.Number }
		},
		"update": func(name, number string) (validator, func() (string, string)) {
			r := &UpdateContactRequest{Name: name, Number: number}
			return r, func() (string, string) { return r.Name, r.Number }
		},
	}
	for kind, make := range makers {
		t.Run(kind+" success trims and normalizes in place", func(t *testing.T) {
			r, fields := make("  Bob  ", "+358 40 123-4567")
			if err := r.validate(); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			name, number := fields()
			if name != "Bob" || number != "+358401234567" {
				t.Errorf("got %q %q, want Bob +358401234567", name, number)
			}
		})
		bad := []struct {
			name, in, number string
			want             error
		}{
			{"empty name", "  ", "+358401234567", validate.ErrNameEmpty},
			{"bad number", " Bob ", "040 123 4567", validate.ErrNumberNotE164},
			{"trunk zero", " Bob ", "+358 40 123 (0) 4567", validate.ErrNumberTrunkZero},
		}
		for _, tc := range bad {
			t.Run(kind+" "+tc.name+" leaves fields unchanged", func(t *testing.T) {
				r, fields := make(tc.in, tc.number)
				err := r.validate()
				if !errors.Is(err, ErrInvalidRequest) {
					t.Errorf("want ErrInvalidRequest, got %v", err)
				}
				if !errors.Is(err, tc.want) {
					t.Errorf("want %v, got %v", tc.want, err)
				}
				name, number := fields()
				if name != tc.in || number != tc.number {
					t.Errorf("fields changed: got %q %q, want %q %q", name, number, tc.in, tc.number)
				}
			})
		}
	}
}
