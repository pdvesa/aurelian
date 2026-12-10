package contact

import (
	"net/http/httptest"
	"strings"
	"testing"
)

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
