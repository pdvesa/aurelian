package contact

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNormalizeNumber(t *testing.T) {
	valid := []struct{ in, want string }{
		{"+358 40 123-4567", "+358401234567"},
		{"00358401234567", "+358401234567"},
		{"(+1) 202.555.0100", "+12025550100"},
		{"+" + strings.Repeat("1", 15), "+" + strings.Repeat("1", 15)},
	}
	for _, tc := range valid {
		t.Run("valid "+tc.in, func(t *testing.T) {
			got, err := normalizeNumber(tc.in)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}

	invalid := []string{
		"040123456", "+0123", "+1", "+" + strings.Repeat("1", 16),
		"abc", "", "   ", "+358\t40123456", "+00123",
	}
	for _, in := range invalid {
		t.Run("invalid "+in, func(t *testing.T) {
			_, err := normalizeNumber(in)
			if !errors.Is(err, ErrInvalidRequest) {
				t.Fatalf("got %v, want ErrInvalidRequest", err)
			}
			if strings.TrimSpace(in) != "" && strings.Contains(err.Error(), in) {
				t.Errorf("error leaks input value: %q", err.Error())
			}
		})
	}
}

func TestValidateContactName(t *testing.T) {
	const number = "+358401234567"

	valid := []struct{ name, in, want string }{
		{"trimmed", "  Bob  ", "Bob"},
		{"tab and newline trimmed", "\tBob\n", "Bob"},
		{"255 multibyte runes", strings.Repeat("ä", 255), strings.Repeat("ä", 255)},
	}
	for _, tc := range valid {
		t.Run("valid "+tc.name, func(t *testing.T) {
			name, num := tc.in, number
			err := validateContact(&name, &num)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if name != tc.want {
				t.Errorf("name: got %q, want %q", name, tc.want)
			}
			if num != number {
				t.Errorf("number: got %q, want %q", num, number)
			}
		})
	}

	invalid := []struct{ name, in string }{
		{"whitespace only", "   "},
		{"empty", ""},
		{"256 multibyte runes", strings.Repeat("ä", 256)},
		{"NUL", "a\x00b"},
		{"tab inside", "a\tb"},
		{"newline inside", "a\nb"},
	}
	for _, tc := range invalid {
		t.Run("invalid "+tc.name, func(t *testing.T) {
			name, num := tc.in, number
			err := validateContact(&name, &num)
			if !errors.Is(err, ErrInvalidRequest) {
				t.Fatalf("got %v, want ErrInvalidRequest", err)
			}
			if strings.Contains(err.Error(), "ä") {
				t.Errorf("error leaks input value: %q", err.Error())
			}
		})
	}
}

func TestValidateContactNumberError(t *testing.T) {
	name, num := "Bob", "040123456"
	err := validateContact(&name, &num)
	if !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("got %v, want ErrInvalidRequest", err)
	}
	if strings.Contains(err.Error(), "040123456") {
		t.Errorf("error leaks input value: %q", err.Error())
	}
}

func TestDecodeJSON(t *testing.T) {
	type body struct {
		Name string `json:"name"`
	}

	t.Run("valid body decodes", func(t *testing.T) {
		r := httptest.NewRequest("POST", "/", strings.NewReader(`{"name":"Bob"}`))
		var b body
		err := decodeJSON(r, &b)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if b.Name != "Bob" {
			t.Errorf("name: got %q, want Bob", b.Name)
		}
	})

	bad := []struct{ name, body string }{
		{"unknown field", `{"name":"Bob","extra":1}`},
		{"trailing object", `{"name":"Bob"}{}`},
		{"trailing garbage", `{"name":"Bob"}x`},
		{"empty body", ``},
		{"malformed", `{bad`},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/", strings.NewReader(tc.body))
			var b body
			err := decodeJSON(r, &b)
			if err == nil {
				t.Fatal("expected error, got nil")
			}
		})
	}
}
