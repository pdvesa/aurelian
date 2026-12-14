package httpjson

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

type body struct {
	Name string `json:"name"`
}

func TestDecode(t *testing.T) {
	tests := []struct {
		name                string
		body                string
		wantErr             bool
		wantTrailingJSON    bool
		wantTrailingGarbage bool
	}{
		{name: "valid", body: `{"name":"Bob"}`},
		{name: "valid with trailing newline", body: "{\"name\":\"Bob\"}\n"},
		{name: "unknown field", body: `{"name":"Bob","extra":1}`, wantErr: true},
		{name: "trailing object", body: `{"name":"Bob"}{}`, wantErr: true, wantTrailingJSON: true},
		{name: "trailing garbage", body: `{"name":"Bob"}x`, wantErr: true, wantTrailingGarbage: true},
		{name: "empty body", body: ``, wantErr: true},
		{name: "malformed", body: `{bad`, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/", strings.NewReader(tt.body))
			got, err := Decode[body](r)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error")
				}
				if got := errors.Is(err, errTrailingJSON); got != tt.wantTrailingJSON {
					t.Errorf("errors.Is(err, errTrailingJSON) = %v, want %v (err: %v)", got, tt.wantTrailingJSON, err)
				}
				if got := errors.Is(err, errTrailingData); got != tt.wantTrailingGarbage {
					t.Errorf("errors.Is(err, errTrailingData) = %v, want %v (err: %v)", got, tt.wantTrailingGarbage, err)
				}
				if got != (body{}) {
					t.Errorf("got %+v, want zero value on error", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Name != "Bob" {
				t.Errorf("name: got %q, want Bob", got.Name)
			}
		})
	}
}

type withID struct {
	ID uuid.UUID `json:"id"`
}

func TestDecodeUUIDField(t *testing.T) {
	valid := uuid.MustParse("6f9619ff-8b86-d011-b42d-00c04fc964ff")
	tests := []struct {
		name    string
		body    string
		want    uuid.UUID
		wantErr bool
	}{
		{name: "valid uuid", body: `{"id":"6f9619ff-8b86-d011-b42d-00c04fc964ff"}`, want: valid},
		{name: "not a uuid", body: `{"id":"not-a-uuid"}`, wantErr: true},
		{name: "number", body: `{"id":123}`, wantErr: true},
		{name: "null", body: `{"id":null}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/", strings.NewReader(tt.body))
			got, err := Decode[withID](r)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error")
				}
				if got != (withID{}) {
					t.Errorf("got %+v, want zero value on error", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.ID != tt.want {
				t.Errorf("id: got %v, want %v", got.ID, tt.want)
			}
		})
	}
}

func TestDecodeNullBody(t *testing.T) {
	r := httptest.NewRequest("POST", "/", strings.NewReader(`null`))
	got, err := Decode[body](r)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != (body{}) {
		t.Errorf("got %+v, want zero value", got)
	}
}
