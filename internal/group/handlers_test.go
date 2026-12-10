package group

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

// statusTimeout is the expected status for timeout/cancel cases (D21 changes it).
const statusTimeout = http.StatusRequestTimeout

const (
	senderID  = "11111111-1111-1111-1111-111111111111"
	groupID   = "22222222-2222-2222-2222-222222222222"
	contactID = "33333333-3333-3333-3333-333333333333"
	stubText  = "boom-secret-internal-detail"
)

var errBoom = errors.New(stubText)

// stubRepo implements repository with function fields and a call counter.
type stubRepo struct {
	calls int

	createGroupFn   func() (Group, error)
	listGroupFn     func() ([]Group, error)
	findGroupFn     func() (Group, error)
	deleteGroupFn   func() error
	updateGroupFn   func() (Group, error)
	addContactFn    func() error
	removeContactFn func() error
	listContactFn   func() ([]ContactDTO, error)
}

func (s *stubRepo) createGroup(context.Context, CreateGroupRequest) (Group, error) {
	s.calls++
	return s.createGroupFn()
}

func (s *stubRepo) listGroup(context.Context) ([]Group, error) {
	s.calls++
	return s.listGroupFn()
}

func (s *stubRepo) findGroup(context.Context, uuid.UUID) (Group, error) {
	s.calls++
	return s.findGroupFn()
}

func (s *stubRepo) deleteGroup(context.Context, uuid.UUID) error {
	s.calls++
	return s.deleteGroupFn()
}

func (s *stubRepo) updateGroup(context.Context, uuid.UUID, UpdateGroupRequest) (Group, error) {
	s.calls++
	return s.updateGroupFn()
}

func (s *stubRepo) addContact(context.Context, uuid.UUID, uuid.UUID) error {
	s.calls++
	return s.addContactFn()
}

func (s *stubRepo) removeContact(context.Context, uuid.UUID, uuid.UUID) error {
	s.calls++
	return s.removeContactFn()
}

func (s *stubRepo) listContact(context.Context, uuid.UUID) ([]ContactDTO, error) {
	s.calls++
	return s.listContactFn()
}

func newTestServer(t *testing.T, repo *stubRepo) *httptest.Server {
	t.Helper()

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := NewHandler(NewService(repo, log), log)

	mux := http.NewServeMux()
	mux.HandleFunc("POST /groups", h.CreateGroup)
	mux.HandleFunc("GET /groups", h.ListGroup)
	mux.HandleFunc("GET /groups/{id}", h.FindGroup)
	mux.HandleFunc("DELETE /groups/{id}", h.DeleteGroup)
	mux.HandleFunc("PUT /groups/{id}", h.UpdateGroup)
	mux.HandleFunc("POST /groups/{groupId}/contacts/{contactId}", h.AddContact)
	mux.HandleFunc("DELETE /groups/{groupId}/contacts/{contactId}", h.RemoveContact)
	mux.HandleFunc("GET /groups/{id}/contacts", h.ListContact)

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// do sends the request and returns status, content type and raw body.
func do(t *testing.T, method, url, body string) (int, string, string) {
	t.Helper()

	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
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
	return resp.StatusCode, resp.Header.Get("Content-Type"), string(raw)
}

func assertErrorResponse(t *testing.T, status int, ct, raw string, wantStatus int, wantMsg string) {
	t.Helper()

	if status != wantStatus {
		t.Errorf("status: got %d, want %d", status, wantStatus)
	}
	if ct != "application/json" {
		t.Errorf("content-type: got %q, want %q", ct, "application/json")
	}
	var body ErrorResponse
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		t.Errorf("decode error body %q: %v", raw, err)
		return
	}
	if body.Status != wantStatus {
		t.Errorf("body status: got %d, want %d", body.Status, wantStatus)
	}
	if body.Message != wantMsg {
		t.Errorf("body message: got %q, want %q", body.Message, wantMsg)
	}
	if strings.Contains(raw, stubText) {
		t.Errorf("body leaks internal error text: %q", raw)
	}
}

func wrapped(sentinel error) error { return fmt.Errorf("repoFunc: %w", sentinel) }

type errCase struct {
	name    string
	err     error
	status  int
	message string
}

// timeoutAndBoom are the cases shared by every endpoint.
func timeoutAndBoom() []errCase {
	return []errCase{
		{"deadline exceeded", context.DeadlineExceeded, statusTimeout, "request timeout"},
		{"canceled", context.Canceled, statusTimeout, "request timeout"},
		{"unexpected error", errBoom, http.StatusInternalServerError, "Internal Server Error"},
	}
}

func TestCreateGroupErrors(t *testing.T) {
	cases := append([]errCase{
		{"foreign key becomes invalid request", wrapped(errForeignKey), http.StatusBadRequest, "invalid request parameter(s)"},
	}, timeoutAndBoom()...)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &stubRepo{createGroupFn: func() (Group, error) { return Group{}, tc.err }}
			srv := newTestServer(t, repo)

			status, ct, raw := do(t, http.MethodPost, srv.URL+"/groups", `{"sender_id":"`+senderID+`","name":"T"}`)
			assertErrorResponse(t, status, ct, raw, tc.status, tc.message)
		})
	}
}

func TestGroupByIDErrors(t *testing.T) {
	notFound := errCase{"not found", wrapped(errNotFound), http.StatusNotFound, "group not found"}
	cases := append([]errCase{notFound}, timeoutAndBoom()...)

	endpoints := []struct {
		name   string
		method string
		body   string
		setup  func(r *stubRepo, err error)
	}{
		{"find", http.MethodGet, "", func(r *stubRepo, err error) {
			r.findGroupFn = func() (Group, error) { return Group{}, err }
		}},
		{"update", http.MethodPut, `{"name":"T"}`, func(r *stubRepo, err error) {
			r.updateGroupFn = func() (Group, error) { return Group{}, err }
		}},
		{"delete", http.MethodDelete, "", func(r *stubRepo, err error) {
			r.deleteGroupFn = func() error { return err }
		}},
	}

	for _, ep := range endpoints {
		for _, tc := range cases {
			t.Run(ep.name+"/"+tc.name, func(t *testing.T) {
				repo := &stubRepo{}
				ep.setup(repo, tc.err)
				srv := newTestServer(t, repo)

				status, ct, raw := do(t, ep.method, srv.URL+"/groups/"+groupID, ep.body)
				assertErrorResponse(t, status, ct, raw, tc.status, tc.message)
			})
		}
	}
}

func TestDeleteGroupSuccess(t *testing.T) {
	repo := &stubRepo{deleteGroupFn: func() error { return nil }}
	srv := newTestServer(t, repo)

	status, _, raw := do(t, http.MethodDelete, srv.URL+"/groups/"+groupID, "")
	if status != http.StatusNoContent {
		t.Errorf("status: got %d, want 204", status)
	}
	if raw != "" {
		t.Errorf("body: got %q, want empty", raw)
	}
}

func TestAddContactErrors(t *testing.T) {
	cases := append([]errCase{
		{"foreign key becomes non-existing", wrapped(errForeignKey), http.StatusNotFound, "resource does not exist"},
		// errNotFound is not a mapped case for addContact, so it falls through to 500.
		{"errNotFound is unmapped for addContact and gives 500", wrapped(errNotFound), http.StatusInternalServerError, "Internal Server Error"},
	}, timeoutAndBoom()...)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &stubRepo{addContactFn: func() error { return tc.err }}
			srv := newTestServer(t, repo)

			status, ct, raw := do(t, http.MethodPost, srv.URL+"/groups/"+groupID+"/contacts/"+contactID, "")
			assertErrorResponse(t, status, ct, raw, tc.status, tc.message)
		})
	}
}

func TestAddContactIdempotentSuccess(t *testing.T) {
	repo := &stubRepo{addContactFn: func() error { return nil }}
	srv := newTestServer(t, repo)

	for i := range 2 {
		status, _, raw := do(t, http.MethodPost, srv.URL+"/groups/"+groupID+"/contacts/"+contactID, "")
		if status != http.StatusNoContent {
			t.Errorf("call %d status: got %d, want 204", i, status)
		}
		if raw != "" {
			t.Errorf("call %d body: got %q, want empty", i, raw)
		}
	}
	if repo.calls != 2 {
		t.Errorf("repo calls: got %d, want 2", repo.calls)
	}
}

func TestRemoveContactErrors(t *testing.T) {
	cases := append([]errCase{
		{"not found becomes non-existing", wrapped(errNotFound), http.StatusNotFound, "resource does not exist"},
	}, timeoutAndBoom()...)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &stubRepo{removeContactFn: func() error { return tc.err }}
			srv := newTestServer(t, repo)

			status, ct, raw := do(t, http.MethodDelete, srv.URL+"/groups/"+groupID+"/contacts/"+contactID, "")
			assertErrorResponse(t, status, ct, raw, tc.status, tc.message)
		})
	}
}

func TestRemoveContactSuccess(t *testing.T) {
	repo := &stubRepo{removeContactFn: func() error { return nil }}
	srv := newTestServer(t, repo)

	status, _, raw := do(t, http.MethodDelete, srv.URL+"/groups/"+groupID+"/contacts/"+contactID, "")
	if status != http.StatusNoContent {
		t.Errorf("status: got %d, want 204", status)
	}
	if raw != "" {
		t.Errorf("body: got %q, want empty", raw)
	}
}

func TestListContactErrors(t *testing.T) {
	okGroup := func() (Group, error) { return Group{}, nil }

	cases := []struct {
		name    string
		find    func() (Group, error)
		list    func() ([]ContactDTO, error)
		status  int
		message string
	}{
		{"findGroup not found", func() (Group, error) { return Group{}, wrapped(errNotFound) }, nil, http.StatusNotFound, "group not found"},
		{"findGroup deadline", func() (Group, error) { return Group{}, context.DeadlineExceeded }, nil, statusTimeout, "request timeout"},
		{"listContact boom", okGroup, func() ([]ContactDTO, error) { return nil, errBoom }, http.StatusInternalServerError, "Internal Server Error"},
		{"listContact deadline", okGroup, func() ([]ContactDTO, error) { return nil, context.DeadlineExceeded }, statusTimeout, "request timeout"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &stubRepo{findGroupFn: tc.find, listContactFn: tc.list}
			srv := newTestServer(t, repo)

			status, ct, raw := do(t, http.MethodGet, srv.URL+"/groups/"+groupID+"/contacts", "")
			assertErrorResponse(t, status, ct, raw, tc.status, tc.message)
		})
	}
}

func TestListContactEmpty(t *testing.T) {
	repo := &stubRepo{
		findGroupFn:   func() (Group, error) { return Group{}, nil },
		listContactFn: func() ([]ContactDTO, error) { return []ContactDTO{}, nil },
	}
	srv := newTestServer(t, repo)

	status, ct, raw := do(t, http.MethodGet, srv.URL+"/groups/"+groupID+"/contacts", "")
	if status != http.StatusOK {
		t.Errorf("status: got %d, want 200", status)
	}
	if ct != "application/json" {
		t.Errorf("content-type: got %q", ct)
	}
	if strings.TrimSpace(raw) != "[]" {
		t.Errorf("body: got %q, want []", raw)
	}
}

func TestListGroupErrors(t *testing.T) {
	for _, tc := range timeoutAndBoom() {
		t.Run(tc.name, func(t *testing.T) {
			repo := &stubRepo{listGroupFn: func() ([]Group, error) { return nil, tc.err }}
			srv := newTestServer(t, repo)

			status, ct, raw := do(t, http.MethodGet, srv.URL+"/groups", "")
			assertErrorResponse(t, status, ct, raw, tc.status, tc.message)
		})
	}
}

// TestHandlerInputErrorsDoNotReachRepo checks that bad input is rejected before the repository.
func TestHandlerInputErrorsDoNotReachRepo(t *testing.T) {
	cases := []struct {
		name    string
		method  string
		path    string
		body    string
		message string
	}{
		{"find invalid id", http.MethodGet, "/groups/not-a-uuid", "", "invalid group_id"},
		{"delete invalid id", http.MethodDelete, "/groups/not-a-uuid", "", "invalid group_id"},
		{"update invalid id", http.MethodPut, "/groups/not-a-uuid", `{"name":"T"}`, "invalid group_id"},
		{"list contacts invalid id", http.MethodGet, "/groups/not-a-uuid/contacts", "", "invalid group_id"},
		{"add invalid group id", http.MethodPost, "/groups/not-a-uuid/contacts/" + contactID, "", "invalid group_id"},
		{"remove invalid group id", http.MethodDelete, "/groups/not-a-uuid/contacts/" + contactID, "", "invalid group_id"},
		{"add invalid contact id", http.MethodPost, "/groups/" + groupID + "/contacts/not-a-uuid", "", "invalid contact_id"},
		{"remove invalid contact id", http.MethodDelete, "/groups/" + groupID + "/contacts/not-a-uuid", "", "invalid contact_id"},
		{"create invalid json", http.MethodPost, "/groups", `{not json`, "invalid json body"},
		{"update invalid json", http.MethodPut, "/groups/" + groupID, `{not json`, "invalid json body"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &stubRepo{}
			srv := newTestServer(t, repo)

			status, ct, raw := do(t, tc.method, srv.URL+tc.path, tc.body)
			assertErrorResponse(t, status, ct, raw, http.StatusBadRequest, tc.message)
			if repo.calls != 0 {
				t.Errorf("repo called %d times, want 0", repo.calls)
			}
		})
	}
}
