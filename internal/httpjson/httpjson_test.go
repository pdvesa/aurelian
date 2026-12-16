package httpjson

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
)

type body struct {
	Name string `json:"name"`
}

func TestDecode(t *testing.T) {
	// Bodies that must decode into body{Name: "Bob"}.
	accepted := []struct {
		name string
		body string
	}{
		{name: "a valid object", body: `{"name":"Bob"}`},
		{name: "a valid object with a trailing newline", body: "{\"name\":\"Bob\"}\n"},
	}

	for _, tc := range accepted {
		t.Run("accepts "+tc.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/", strings.NewReader(tc.body))

			got, err := Decode[body](r)

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Name != "Bob" {
				t.Errorf("name = %q, want Bob", got.Name)
			}
		})
	}

	// Bodies that must fail and return the zero value. The two bools say which
	// trailing-data error is expected; all other rows must be neither.
	rejected := []struct {
		name             string
		body             string
		wantTrailingJSON bool
		wantTrailingData bool
	}{
		{name: "an unknown field", body: `{"name":"Bob","extra":1}`},
		// Known gap (D05, S24): encoding/json v1 accepts duplicate keys and keeps the
		// last one. Un-comment when httpjson.Decode moves to encoding/json/v2.
		// {name: "a duplicate key", body: `{"name":"Bob","name":"Bobby"}`},
		{name: "a second JSON object after the first", body: `{"name":"Bob"}{}`, wantTrailingJSON: true},
		{name: "garbage after the object", body: `{"name":"Bob"}x`, wantTrailingData: true},
		{name: "an empty body", body: ``},
		{name: "an unfinished object", body: `{bad`},
		{name: "a value without quotes", body: `{"name":Bob}`},
		{name: "a key without quotes", body: `{name:"Bob"}`},
	}

	for _, tc := range rejected {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/", strings.NewReader(tc.body))

			got, err := Decode[body](r)

			if err == nil {
				t.Fatal("expected error")
			}
			if gotJSON := errors.Is(err, errTrailingJSON); gotJSON != tc.wantTrailingJSON {
				t.Errorf("errors.Is(err, errTrailingJSON) = %v, want %v (err: %v)", gotJSON, tc.wantTrailingJSON, err)
			}
			if gotData := errors.Is(err, errTrailingData); gotData != tc.wantTrailingData {
				t.Errorf("errors.Is(err, errTrailingData) = %v, want %v (err: %v)", gotData, tc.wantTrailingData, err)
			}
			if got != (body{}) {
				t.Errorf("got %+v, want zero value on error", got)
			}
		})
	}
}

// encoding/json treats null as "no value", so it decodes without error and leaves
// the zero value.
func TestDecodeAcceptsNullAsZeroValue(t *testing.T) {
	r := httptest.NewRequest("POST", "/", strings.NewReader(`null`))

	got, err := Decode[body](r)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != (body{}) {
		t.Errorf("got %+v, want zero value", got)
	}
}
