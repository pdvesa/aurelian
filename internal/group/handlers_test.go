package group

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDecodeJSON(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		wantErr bool
	}{
		{name: "valid", body: `{"name":"Team"}`},
		{name: "valid with trailing newline", body: "{\"name\":\"Team\"}\n"},
		{name: "unknown field", body: `{"name":"Team","id":"x"}`, wantErr: true},
		{name: "trailing object", body: `{"name":"Team"}{}`, wantErr: true},
		{name: "trailing garbage", body: `{"name":"Team"}x`, wantErr: true},
		{name: "empty body", body: ``, wantErr: true},
		{name: "malformed", body: `{bad`, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/groups", strings.NewReader(tt.body))
			var got UpdateGroupRequest
			err := decodeJSON(req, &got)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Name != "Team" {
				t.Fatalf("name = %q", got.Name)
			}
		})
	}
}
