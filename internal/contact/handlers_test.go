package contact

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// timeoutStatus is the status expected for context deadline/cancel errors.
// D21 changes 408 to 503; update only here.
const timeoutStatus = http.StatusRequestTimeout

const (
	validBody = `{"name":"A","number":"+358401234567"}`
	boomText  = "boom-secret-detail"
	someID    = "11111111-1111-1111-1111-111111111111"
)

type stubRepo struct {
	createFn func(ctx context.Context, req CreateContactRequest) (Contact, error)
	listFn   func(ctx context.Context) ([]Contact, error)
	findFn   func(ctx context.Context, id uuid.UUID) (Contact, error)
	deleteFn func(ctx context.Context, id uuid.UUID) error
	updateFn func(ctx context.Context, id uuid.UUID, req UpdateContactRequest) (Contact, error)
	groupFn  func(ctx context.Context, id uuid.UUID) ([]GroupDTO, error)

	calls int
}

func (s *stubRepo) createContact(ctx context.Context, req CreateContactRequest) (Contact, error) {
	s.calls++
	return s.createFn(ctx, req)
}

func (s *stubRepo) listContact(ctx context.Context) ([]Contact, error) {
	s.calls++
	return s.listFn(ctx)
}

func (s *stubRepo) findContact(ctx context.Context, id uuid.UUID) (Contact, error) {
	s.calls++
	return s.findFn(ctx, id)
}

func (s *stubRepo) deleteContact(ctx context.Context, id uuid.UUID) error {
	s.calls++
	return s.deleteFn(ctx, id)
}

func (s *stubRepo) updateContact(ctx context.Context, id uuid.UUID, req UpdateContactRequest) (Contact, error) {
	s.calls++
	return s.updateFn(ctx, id, req)
}

func (s *stubRepo) listGroup(ctx context.Context, id uuid.UUID) ([]GroupDTO, error) {
	s.calls++
	return s.groupFn(ctx, id)
}

func newTestServer(t *testing.T, repo *stubRepo) *httptest.Server {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := NewHandler(NewService(repo, log), log)

	mux := http.NewServeMux()
	mux.HandleFunc("POST /contacts", h.CreateContact)
	mux.HandleFunc("GET /contacts", h.ListContact)
	mux.HandleFunc("GET /contacts/{id}", h.FindContact)
	mux.HandleFunc("DELETE /contacts/{id}", h.DeleteContact)
	mux.HandleFunc("PUT /contacts/{id}", h.UpdateContact)
	mux.HandleFunc("GET /contacts/{id}/groups", h.ListGroup)

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func doRequest(t *testing.T, method, url, body string) (*http.Response, []byte) {
	t.Helper()
	var rdr io.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(context.Background(), method, url, rdr)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return resp, raw
}

func assertErrorResponse(t *testing.T, resp *http.Response, raw []byte, status int, message string) {
	t.Helper()
	if resp.StatusCode != status {
		t.Errorf("status: got %d, want %d", resp.StatusCode, status)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("content-type: got %q, want application/json", ct)
	}
	var body ErrorResponse
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("decode body %q: %v", raw, err)
	}
	if body.Status != status {
		t.Errorf("body status: got %d, want %d", body.Status, status)
	}
	if body.Message != message {
		t.Errorf("body message: got %q, want %q", body.Message, message)
	}
	if status == http.StatusInternalServerError && strings.Contains(string(raw), boomText) {
		t.Errorf("500 body leaks internal error text: %s", raw)
	}
}

type errCase struct {
	name    string
	err     error
	status  int
	message string
}

func errCases() []errCase {
	return []errCase{
		{"not found", fmt.Errorf("op: %w", errNotFound), http.StatusNotFound, "contact not found"},
		{"deadline", fmt.Errorf("op: %w", context.DeadlineExceeded), timeoutStatus, "request timeout"},
		{"canceled", fmt.Errorf("op: %w", context.Canceled), timeoutStatus, "request timeout"},
		{"unknown", errors.New(boomText), http.StatusInternalServerError, "Internal Server Error"},
	}
}

func TestFindContactErrorMapping(t *testing.T) {
	for _, tc := range errCases() {
		t.Run(tc.name, func(t *testing.T) {
			repo := &stubRepo{findFn: func(context.Context, uuid.UUID) (Contact, error) { return Contact{}, tc.err }}
			srv := newTestServer(t, repo)
			resp, raw := doRequest(t, http.MethodGet, srv.URL+"/contacts/"+someID, "")
			assertErrorResponse(t, resp, raw, tc.status, tc.message)
		})
	}
}

func TestUpdateContactErrorMapping(t *testing.T) {
	for _, tc := range errCases() {
		t.Run(tc.name, func(t *testing.T) {
			repo := &stubRepo{updateFn: func(context.Context, uuid.UUID, UpdateContactRequest) (Contact, error) {
				return Contact{}, tc.err
			}}
			srv := newTestServer(t, repo)
			resp, raw := doRequest(t, http.MethodPut, srv.URL+"/contacts/"+someID, validBody)
			assertErrorResponse(t, resp, raw, tc.status, tc.message)
		})
	}
}

func TestDeleteContactErrorMapping(t *testing.T) {
	for _, tc := range errCases() {
		t.Run(tc.name, func(t *testing.T) {
			repo := &stubRepo{deleteFn: func(context.Context, uuid.UUID) error { return tc.err }}
			srv := newTestServer(t, repo)
			resp, raw := doRequest(t, http.MethodDelete, srv.URL+"/contacts/"+someID, "")
			assertErrorResponse(t, resp, raw, tc.status, tc.message)
		})
	}

	t.Run("success", func(t *testing.T) {
		repo := &stubRepo{deleteFn: func(context.Context, uuid.UUID) error { return nil }}
		srv := newTestServer(t, repo)
		resp, raw := doRequest(t, http.MethodDelete, srv.URL+"/contacts/"+someID, "")
		if resp.StatusCode != http.StatusNoContent {
			t.Errorf("status: got %d, want 204", resp.StatusCode)
		}
		if len(raw) != 0 {
			t.Errorf("body: got %q, want empty", raw)
		}
	})
}

func TestListGroupErrorMapping(t *testing.T) {
	okFind := func(context.Context, uuid.UUID) (Contact, error) { return Contact{}, nil }

	tests := []struct {
		name    string
		find    func(context.Context, uuid.UUID) (Contact, error)
		groups  func(context.Context, uuid.UUID) ([]GroupDTO, error)
		status  int
		message string
	}{
		{
			name: "contact not found",
			find: func(context.Context, uuid.UUID) (Contact, error) {
				return Contact{}, fmt.Errorf("findContact: %w", errNotFound)
			},
			status:  http.StatusNotFound,
			message: "contact not found",
		},
		{
			name:    "list deadline",
			find:    okFind,
			groups:  func(context.Context, uuid.UUID) ([]GroupDTO, error) { return nil, context.DeadlineExceeded },
			status:  timeoutStatus,
			message: "request timeout",
		},
		{
			name:    "list unknown",
			find:    okFind,
			groups:  func(context.Context, uuid.UUID) ([]GroupDTO, error) { return nil, errors.New(boomText) },
			status:  http.StatusInternalServerError,
			message: "Internal Server Error",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := &stubRepo{findFn: tc.find, groupFn: tc.groups}
			srv := newTestServer(t, repo)
			resp, raw := doRequest(t, http.MethodGet, srv.URL+"/contacts/"+someID+"/groups", "")
			assertErrorResponse(t, resp, raw, tc.status, tc.message)
		})
	}

	t.Run("empty list", func(t *testing.T) {
		repo := &stubRepo{
			findFn:  okFind,
			groupFn: func(context.Context, uuid.UUID) ([]GroupDTO, error) { return []GroupDTO{}, nil },
		}
		srv := newTestServer(t, repo)
		resp, raw := doRequest(t, http.MethodGet, srv.URL+"/contacts/"+someID+"/groups", "")
		if resp.StatusCode != http.StatusOK {
			t.Errorf("status: got %d, want 200", resp.StatusCode)
		}
		if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("content-type: got %q", ct)
		}
		if got := strings.TrimSpace(string(raw)); got != "[]" {
			t.Errorf("body: got %q, want []", got)
		}
	})
}

func TestCreateContactErrorMapping(t *testing.T) {
	for _, tc := range errCases() {
		if tc.name != "deadline" && tc.name != "unknown" {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			repo := &stubRepo{createFn: func(context.Context, CreateContactRequest) (Contact, error) { return Contact{}, tc.err }}
			srv := newTestServer(t, repo)
			resp, raw := doRequest(t, http.MethodPost, srv.URL+"/contacts", validBody)
			assertErrorResponse(t, resp, raw, tc.status, tc.message)
		})
	}
}

func TestListContactErrorMapping(t *testing.T) {
	for _, tc := range errCases() {
		if tc.name != "deadline" && tc.name != "unknown" {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			repo := &stubRepo{listFn: func(context.Context) ([]Contact, error) { return nil, tc.err }}
			srv := newTestServer(t, repo)
			resp, raw := doRequest(t, http.MethodGet, srv.URL+"/contacts", "")
			assertErrorResponse(t, resp, raw, tc.status, tc.message)
		})
	}
}

func TestHandlerInputErrorsSkipRepository(t *testing.T) {
	tests := []struct {
		name    string
		method  string
		path    string
		body    string
		message string
	}{
		{"get invalid uuid", http.MethodGet, "/contacts/not-a-uuid", "", "invalid contact_id"},
		{"put invalid uuid", http.MethodPut, "/contacts/not-a-uuid", validBody, "invalid contact_id"},
		{"delete invalid uuid", http.MethodDelete, "/contacts/not-a-uuid", "", "invalid contact_id"},
		{"post invalid json", http.MethodPost, "/contacts", `{"name":`, "invalid json body"},
		{"put invalid json", http.MethodPut, "/contacts/" + someID, `{"name":`, "invalid json body"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := &stubRepo{}
			srv := newTestServer(t, repo)
			resp, raw := doRequest(t, tc.method, srv.URL+tc.path, tc.body)
			assertErrorResponse(t, resp, raw, http.StatusBadRequest, tc.message)
			if repo.calls != 0 {
				t.Errorf("repository called %d times, want 0", repo.calls)
			}
		})
	}
}
