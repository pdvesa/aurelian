package group

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

const distinctive = "zq9Xv-leak"

func TestValidateName(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    string
		invalid bool
	}{
		{name: "trims spaces", in: "  Team  ", want: "Team"},
		{name: "trims tab and newline", in: "\tTeam\n", want: "Team"},
		{name: "whitespace only", in: "   ", invalid: true},
		{name: "empty", in: "", invalid: true},
		{name: "255 multibyte runes", in: strings.Repeat("ä", 255), want: strings.Repeat("ä", 255)},
		{name: "256 multibyte runes", in: strings.Repeat("ä", 256), invalid: true},
		{name: "NUL inside", in: "a\x00b", invalid: true},
		{name: "tab inside", in: "a\tb", invalid: true},
		{name: "newline inside", in: "a\nb", invalid: true},
		{name: "distinctive value with control char", in: distinctive + "\x01" + distinctive, invalid: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := tt.in
			err := validateName(&in)
			if tt.invalid {
				if !errors.Is(err, ErrInvalidRequest) {
					t.Fatalf("want ErrInvalidRequest, got %v", err)
				}
				if strings.Contains(err.Error(), distinctive) {
					t.Fatalf("error leaks input: %q", err.Error())
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if in != tt.want {
				t.Fatalf("name = %q, want %q", in, tt.want)
			}
		})
	}
}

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

func TestDecodeJSON(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		wantErr bool
	}{
		{name: "valid", body: `{"name":"Team"}`},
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
