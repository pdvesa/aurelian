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
		{"\t+358401234567\n", "+358401234567"},
		{"+44 (0)20 7946 0958", "+442079460958"},
		{"+358 (0)40 123 4567", "+358401234567"},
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
		"abc", "", "   ", "+358\t40123456", "+00123", "(0)40 123",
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
		{"leading ZWJ", "\u200dBob", "\u200dBob"},
		{"Persian name with ZWNJ", "می\u200cخواهم", "می\u200cخواهم"},
		{"LRM and RLM", "a\u200eb\u200fc", "a\u200eb\u200fc"},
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

	const marker = "Zq9distinct"
	invalid := []struct{ name, in string }{
		{"whitespace only", "   "},
		{"empty", ""},
		{"256 multibyte runes", strings.Repeat("ä", 256)},
		{"too long with marker", marker + strings.Repeat("a", 256)},
		{"NUL", marker + "\x00b"},
		{"tab inside", marker + "\tb"},
		{"newline inside", marker + "\nb"},
		{"only ZWSP", "\u200b"},
		{"ZWSP inside", marker + "\u200b"},
		{"RLO", marker + "\u202e" + "b"},
		{"LRI", marker + "\u2066" + "b"},
		{"line separator", marker + "\u2028" + "b"},
		{"BOM inside", marker + "\ufeff" + "b"},
		{"word joiner", marker + "\u2060" + "b"},
		{"only ZWJ", "\u200d"},
	}
	for _, tc := range invalid {
		t.Run("invalid "+tc.name, func(t *testing.T) {
			name, num := tc.in, number
			err := validateContact(&name, &num)
			if !errors.Is(err, ErrInvalidRequest) {
				t.Fatalf("got %v, want ErrInvalidRequest", err)
			}
			for _, leak := range []string{"ä", marker, "\u200b", "\u200d", "\u202e", "\u2066", "\u2028", "\ufeff", "\u2060"} {
				if strings.Contains(err.Error(), leak) {
					t.Errorf("error leaks input value %q: %q", leak, err.Error())
				}
			}
		})
	}
}

func TestValidateContactNameReasons(t *testing.T) {
	cases := []struct{ in, want string }{
		{"\u200b", "name: forbidden character"},
		{"a\u202eb", "name: forbidden character"},
		{"a\u2066b", "name: forbidden character"},
		{"a\u2028b", "name: forbidden character"},
		{"a\ufeffb", "name: forbidden character"},
		{"\u200d", "name: nothing visible"},
	}
	for _, tc := range cases {
		t.Run(tc.want+" "+tc.in, func(t *testing.T) {
			name, num := tc.in, "+358401234567"
			err := validateContact(&name, &num)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want reason %q", err, tc.want)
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

	t.Run("valid body with trailing newline decodes", func(t *testing.T) {
		r := httptest.NewRequest("POST", "/", strings.NewReader("{\"name\":\"Bob\"}\n"))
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
