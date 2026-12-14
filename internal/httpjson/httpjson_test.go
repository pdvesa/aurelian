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
		// Known gap (D05, S24): encoding/json v1 accepts duplicate keys and keeps the
		// last one. Un-comment when httpjson.Decode moves to encoding/json/v2.
		// {name: "name overwrite", body: `{"name":"Bob","name":"Bobby"}`, wantErr: true},
		{name: "trailing object", body: `{"name":"Bob"}{}`, wantErr: true, wantTrailingJSON: true},
		{name: "trailing garbage", body: `{"name":"Bob"}x`, wantErr: true, wantTrailingGarbage: true},
		{name: "empty body", body: ``, wantErr: true},
		{name: "malformed vol 1", body: `{bad`, wantErr: true},
		{name: "malformed vol 2", body: `{"name":Bob}`, wantErr: true},
		{name: "malformed vol 3", body: `{name:"Bob"}`, wantErr: true},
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
