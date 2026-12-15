//go:build integration

package contact_test

import (
	"aurelian/internal/contact"
	"aurelian/internal/logging"
	"aurelian/internal/testutil"
	"aurelian/internal/validate"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

/*
	random notes:
	- input validation (D05) is unit tested in internal/validate and internal/httpjson; this file checks it over HTTP
	- likely should have used some testing library :)
*/

var (
	testServer *httptest.Server
	testPool   *pgxpool.Pool
	debug      = flag.Bool("debug", false, "enable debug info")
)

func TestMain(m *testing.M) {
	flag.Parse()

	log := logging.NewSlogLogger(*debug)

	pool, err := testutil.NewTestPGXPool(log)
	if err != nil {
		// already printed the cause
		os.Exit(1)
	}
	testPool = pool

	repo := contact.NewPGXRepository(pool, log)
	svc := contact.NewService(repo, log)
	h := contact.NewHandler(svc, log)

	mux := http.NewServeMux()

	mux.HandleFunc("POST /contacts", h.CreateContact)
	mux.HandleFunc("GET /contacts", h.ListContact)
	mux.HandleFunc("GET /contacts/{id}", h.FindContact)
	mux.HandleFunc("DELETE /contacts/{id}", h.DeleteContact)
	mux.HandleFunc("PUT /contacts/{id}", h.UpdateContact)
	mux.HandleFunc("GET /contacts/{id}/groups", h.ListGroup)

	testServer = httptest.NewServer(mux)

	status := m.Run()

	testPool.Close()
	testServer.Close()

	os.Exit(status)
}

/* HELPERS */

func truncate(t *testing.T) {
	t.Helper()
	testutil.Truncate(t, testPool, "contacts")
}

// few funcs require group insertion and vanilla trunc doesnt get it
func truncateGroups(t *testing.T) {
	t.Helper()
	testutil.Truncate(t, testPool, "contact_groups")
}

const defaultSenderID = "11111111-1111-1111-1111-111111111111"

/*
THESE COULD BE JUST CALLING ENDPOINTS, MAYBE INTEGRATIONS COULD BE MOVED TO STAY AT CMD LEVEL
and leave the currently non existing unit tests reside in package level
*/
func mustCreateContact(t *testing.T, name, number string) uuid.UUID {
	t.Helper()

	var id uuid.UUID
	err := testPool.QueryRow(context.Background(),
		`INSERT INTO contacts (id, name, number, created_at) VALUES ($1, $2, $3, NOW()) RETURNING id`,
		uuid.New(), name, number,
	).Scan(&id)
	if err != nil {
		t.Fatalf("mustCreateContact: %v", err)
	}

	return id
}

func mustCreateGroup(t *testing.T, name string) uuid.UUID {
	t.Helper()

	var id uuid.UUID
	err := testPool.QueryRow(context.Background(),
		`INSERT INTO contact_groups (id, sender_id, name, created_at) VALUES ($1, $2, $3, NOW()) RETURNING id`,
		uuid.New(), defaultSenderID, name,
	).Scan(&id)
	if err != nil {
		t.Fatalf("mustCreateGroup: %v", err)
	}

	return id
}

func mustInsertGroupMembership(t *testing.T, groupID, contactID uuid.UUID) {
	t.Helper()

	ct, err := testPool.Exec(context.Background(),
		`INSERT INTO contact_group_members (group_id, contact_id) VALUES ($1, $2)`,
		groupID, contactID,
	)
	if err != nil {
		t.Fatalf("mustInsertGroupMembership: %v", err)
	}

	if ct.RowsAffected() == 0 {
		t.Fatalf("mustInsertGroupMembership: WORLD IS BURNING")
	}
}

func assertStatus(t *testing.T, response *http.Response, correct int) {
	t.Helper()
	if response.StatusCode != correct {
		t.Errorf("status: got %d, correct %d", response.StatusCode, correct)
	}
}

func assertJSONContentType(t *testing.T, response *http.Response) {
	t.Helper()
	if ct := response.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("content-type: got %q, want %q", ct, "application/json")
	}
}

func assertErrorBody(t *testing.T, response *http.Response, status int, message string) {
	t.Helper()
	assertStatus(t, response, status)
	assertJSONContentType(t, response)

	var body contact.ErrorResponse
	err := json.NewDecoder(response.Body).Decode(&body)
	if err != nil {
		t.Errorf("decode error body: %v", err)
		return
	}
	if body.Status != status {
		t.Errorf("body status: got %d, want %d", body.Status, status)
	}
	if body.Message != message {
		t.Errorf("body message: got %q, want %q", body.Message, message)
	}
}

func countRows(t *testing.T, query string, args ...any) int {
	t.Helper()

	var n int
	err := testPool.QueryRow(context.Background(), query, args...).Scan(&n)
	if err != nil {
		t.Fatalf("countRows: %v", err)
	}

	return n
}

// sendJSON sends a request with a JSON body and returns the response (caller closes body).
func sendJSON(t *testing.T, method, url, body string) *http.Response {
	t.Helper()

	request, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}

	return response
}

// storedContact returns the name and number stored for a contact.
func storedContact(t *testing.T, id uuid.UUID) (string, string) {
	t.Helper()

	var name, number string
	err := testPool.QueryRow(context.Background(),
		`SELECT name, number FROM contacts WHERE id = $1`, id).Scan(&name, &number)
	if err != nil {
		t.Fatalf("select contact: %v", err)
	}

	return name, number
}

// createdID decodes the id from a create response body.
func createdID(t *testing.T, response *http.Response) uuid.UUID {
	t.Helper()

	var id uuid.UUID
	err := json.NewDecoder(response.Body).Decode(&id)
	if err != nil {
		t.Fatalf("decode id: %v", err)
	}

	return id
}

/* HELPERS END */

/* TESTS */

func TestCreateContact(t *testing.T) {
	truncate(t)
	truncateGroups(t)

	t.Run("valid request returns 201 and UUID", func(t *testing.T) {
		body := `{"name":"Keisari","number":"+123456789"}`
		response, err := http.Post(testServer.URL+"/contacts", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusCreated)
		assertJSONContentType(t, response)

		var id uuid.UUID
		err = json.NewDecoder(response.Body).Decode(&id)
		if err != nil {
			t.Fatalf("decode id: %v", err)
		}
		if id == uuid.Nil {
			t.Error("non-nil UUID expected")
		}
	})
}

func TestListContact(t *testing.T) {
	truncate(t)

	t.Run("empty table returns 200 and empty array", func(t *testing.T) {
		response, err := http.Get(testServer.URL + "/contacts")
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusOK)
		assertJSONContentType(t, response)

		var contacts []contact.Contact
		err = json.NewDecoder(response.Body).Decode(&contacts)
		if err != nil {
			t.Fatalf("decode: %v", err)
		}

		if len(contacts) != 0 {
			t.Errorf("empty slice expected, got %d contacts", len(contacts))
		}

		if contacts == nil {
			t.Errorf("empty slice expected, got nil")
		}
	})

	t.Run("valid request returns 200 and all contacts ascending by name", func(t *testing.T) {
		mustCreateContact(t, "Gorilla", "+1234")
		mustCreateContact(t, "Apina", "+9999")
		mustCreateContact(t, "Banaani", "+1111")

		response, err := http.Get(testServer.URL + "/contacts")
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusOK)
		assertJSONContentType(t, response)

		var contacts []contact.Contact
		err = json.NewDecoder(response.Body).Decode(&contacts)
		if err != nil {
			t.Fatalf("decode: %v", err)
		}

		if len(contacts) != 3 {
			t.Fatalf("3 contacts expected , got %d", len(contacts))
		}

		correct := []struct{ name, number string }{
			{"Apina", "+9999"},
			{"Banaani", "+1111"},
			{"Gorilla", "+1234"},
		}

		// should be in ascending order so checking in anonynmous struct creation order should be fine
		for i, c := range correct {
			if contacts[i].ID == uuid.Nil {
				t.Errorf("contact %d uuid is nil", i)
			}

			if contacts[i].Name != c.name {
				t.Errorf("contact %d name: got %q, want %q", i, contacts[i].Name, c.name)
			}

			if contacts[i].Number != c.number {
				t.Errorf("contact %d number: got %q, want %q", i, contacts[i].Number, c.number)
			}
		}
	})
}

func TestFindContact(t *testing.T) {
	truncate(t)

	t.Run("existing contact returns 200 and full contact", func(t *testing.T) {
		id := mustCreateContact(t, "Keisari", "+123456789")

		response, err := http.Get(fmt.Sprintf("%s/contacts/%s", testServer.URL, id))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusOK)
		assertJSONContentType(t, response)

		var c contact.Contact
		err = json.NewDecoder(response.Body).Decode(&c)
		if err != nil {
			t.Fatalf("decode: %v", err)
		}

		if c.ID != id {
			t.Errorf("id: got %v, want %v", c.ID, id)
		}

		if c.Name != "Keisari" {
			t.Errorf("name: got %q, want %q", c.Name, "Keisari")
		}

		if c.Number != "+123456789" {
			t.Errorf("number: got %q, want %q", c.Number, "+123456789")
		}
	})

	t.Run("non-existent UUID returns 404", func(t *testing.T) {
		response, err := http.Get(fmt.Sprintf("%s/contacts/%s", testServer.URL, uuid.New()))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertErrorBody(t, response, http.StatusNotFound, contact.ErrContactNotFound.Error())
	})

	t.Run("invalid UUID returns 400", func(t *testing.T) {
		response, err := http.Get(testServer.URL + "/contacts/invalid-uuid")
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertErrorBody(t, response, http.StatusBadRequest, contact.ErrInvalidContactID.Error())
	})
}

func TestDeleteContact(t *testing.T) {
	truncate(t)

	t.Run("existing contact returns 204 and is deleted", func(t *testing.T) {
		id := mustCreateContact(t, "Keisari", "+123456789")

		request, err := http.NewRequest(http.MethodDelete, fmt.Sprintf("%s/contacts/%s", testServer.URL, id), nil)
		if err != nil {
			t.Fatal(err)
		}

		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}

		assertStatus(t, response, http.StatusNoContent)

		response.Body.Close()

		response, err = http.Get(fmt.Sprintf("%s/contacts/%s", testServer.URL, id))
		if err != nil {
			t.Fatal(err)
		}

		assertErrorBody(t, response, http.StatusNotFound, contact.ErrContactNotFound.Error())

		response.Body.Close()
	})

	t.Run("non-existent UUID returns 404", func(t *testing.T) {
		request, err := http.NewRequest(http.MethodDelete, fmt.Sprintf("%s/contacts/%s", testServer.URL, uuid.New()), nil)
		if err != nil {
			t.Fatal(err)
		}

		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertErrorBody(t, response, http.StatusNotFound, contact.ErrContactNotFound.Error())
	})

	t.Run("invalid UUID returns 400", func(t *testing.T) {
		request, err := http.NewRequest(http.MethodDelete, testServer.URL+"/contacts/invalid-uuid", nil)
		if err != nil {
			t.Fatal(err)
		}

		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertErrorBody(t, response, http.StatusBadRequest, contact.ErrInvalidContactID.Error())
	})
}

func TestUpdateContact(t *testing.T) {
	truncate(t)

	t.Run("valid request returns 200 and updated fields", func(t *testing.T) {
		id := mustCreateContact(t, "Keisari", "+123456789")
		body := `{"name":"Apina","number":"+9999"}`

		request, err := http.NewRequest(http.MethodPut, fmt.Sprintf("%s/contacts/%s", testServer.URL, id), strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/json")

		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusOK)
		assertJSONContentType(t, response)

		var c contact.Contact
		err = json.NewDecoder(response.Body).Decode(&c)
		if err != nil {
			t.Fatalf("decode: %v", err)
		}

		if c.ID != id {
			t.Errorf("id: got %v, want %v", c.ID, id)
		}

		if c.Name != "Apina" {
			t.Errorf("name: got %q, want %q", c.Name, "Apina")
		}

		if c.Number != "+9999" {
			t.Errorf("number: got %q, want %q", c.Number, "+9999")
		}
	})

	t.Run("non-existent UUID returns 404", func(t *testing.T) {
		truncate(t)

		body := `{"name":"Keisari","number":"+123456789"}`

		request, err := http.NewRequest(http.MethodPut, fmt.Sprintf("%s/contacts/%s", testServer.URL, uuid.New()), strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/json")

		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertErrorBody(t, response, http.StatusNotFound, contact.ErrContactNotFound.Error())
	})

	t.Run("invalid UUID returns 400", func(t *testing.T) {
		truncate(t)

		body := `{"name":"Keisari","number":"+123456789"}`

		request, err := http.NewRequest(http.MethodPut, testServer.URL+"/contacts/invalid-uuid", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/json")

		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertErrorBody(t, response, http.StatusBadRequest, contact.ErrInvalidContactID.Error())
	})
}

func TestListGroupsForContact(t *testing.T) {
	truncate(t)

	t.Run("contact with no groups returns 200 and empty array", func(t *testing.T) {
		id := mustCreateContact(t, "Keisari", "+123456789")

		response, err := http.Get(fmt.Sprintf("%s/contacts/%s/groups", testServer.URL, id))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusOK)
		assertJSONContentType(t, response)

		var groups []contact.GroupDTO
		err = json.NewDecoder(response.Body).Decode(&groups)
		if err != nil {
			t.Fatalf("decode: %v", err)
		}

		if len(groups) != 0 {
			t.Errorf("expected empty slice, got %d groups", len(groups))
		}

		if groups == nil {
			t.Errorf("empty slice expected, got nil")
		}
	})

	t.Run("contact with groups returns 200 and groups in ascending order by name", func(t *testing.T) {
		truncate(t)

		contactID := mustCreateContact(t, "Keisari", "+123456789")
		groupID1 := mustCreateGroup(t, "VIP")
		groupID2 := mustCreateGroup(t, "Eläintarha")
		mustInsertGroupMembership(t, groupID1, contactID)
		mustInsertGroupMembership(t, groupID2, contactID)

		response, err := http.Get(fmt.Sprintf("%s/contacts/%s/groups", testServer.URL, contactID))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusOK)
		assertJSONContentType(t, response)

		var groups []contact.GroupDTO
		err = json.NewDecoder(response.Body).Decode(&groups)
		if err != nil {
			t.Fatalf("decode: %v", err)
		}

		if len(groups) != 2 {
			t.Fatalf("expected 2 groups, got %d", len(groups))
		}

		// ascending, i hate indexing like this and hardcoding
		// but i guess these tests should not change that much :)()()()()()()()
		if groups[0].ID != groupID2 {
			t.Errorf("group id: got %v, want %v", groups[0].ID, groupID2)
		}

		if groups[1].ID != groupID1 {
			t.Errorf("group id: got %v, want %v", groups[1].ID, groupID1)
		}

		if groups[0].Name != "Eläintarha" {
			t.Errorf("group name: got %q, want %q", groups[0].Name, "Eläintarha")
		}

		if groups[1].Name != "VIP" {
			t.Errorf("group name: got %q, want %q", groups[1].Name, "VIP")
		}
	})

	t.Run("non-existent contact UUID returns 404", func(t *testing.T) {
		truncate(t)

		response, err := http.Get(fmt.Sprintf("%s/contacts/%s/groups", testServer.URL, uuid.New()))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertErrorBody(t, response, http.StatusNotFound, contact.ErrContactNotFound.Error())
	})

	t.Run("invalid UUID returns 400", func(t *testing.T) {
		truncate(t)

		response, err := http.Get(testServer.URL + "/contacts/invalid-uuid/groups")
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertErrorBody(t, response, http.StatusBadRequest, contact.ErrInvalidContactID.Error())
	})
}

func TestDeleteContactCascadesMembership(t *testing.T) {
	truncate(t)
	truncateGroups(t)

	contactID := mustCreateContact(t, "Keisari", "+123456789")
	groupID := mustCreateGroup(t, "VIP")
	mustInsertGroupMembership(t, groupID, contactID)

	response := sendJSON(t, http.MethodDelete, fmt.Sprintf("%s/contacts/%s", testServer.URL, contactID), "")
	defer response.Body.Close()

	assertStatus(t, response, http.StatusNoContent)

	if n := countRows(t, `SELECT count(*) FROM contact_group_members WHERE contact_id = $1`, contactID); n != 0 {
		t.Errorf("memberships after delete: got %d, want 0", n)
	}

	if n := countRows(t, `SELECT count(*) FROM contact_groups WHERE id = $1`, groupID); n != 1 {
		t.Errorf("group rows after contact delete: got %d, want 1", n)
	}
}

// TestContactInput checks that the HTTP layer and the DB are wired to the shared
// input rules. The rules themselves are unit-tested in internal/validate and
// service_test.go; each case here is one path through handler, service and SQL.
// Same in groups, can't be bothered to copy this to get merge conflict
func TestContactInput(t *testing.T) {
	truncate(t)

	t.Run("create with an unknown field returns 400 and stores nothing", func(t *testing.T) {
		truncate(t)
		body := fmt.Sprintf(`{"name":"a","number":"+1234","id":%q}`, uuid.New())

		response := sendJSON(t, http.MethodPost, testServer.URL+"/contacts", body)
		defer response.Body.Close()

		assertErrorBody(t, response, http.StatusBadRequest, contact.ErrInvalidJSON.Error())
		if n := countRows(t, `SELECT count(*) FROM contacts`); n != 0 {
			t.Errorf("contacts stored: got %d, want 0", n)
		}
	})

	t.Run("update with trailing data returns 400 and leaves the contact unchanged", func(t *testing.T) {
		truncate(t)
		id := mustCreateContact(t, "Keisari", "+123456789")

		response := sendJSON(t, http.MethodPut, fmt.Sprintf("%s/contacts/%s", testServer.URL, id),
			`{"name":"b","number":"+1234"}{}`)
		defer response.Body.Close()

		assertErrorBody(t, response, http.StatusBadRequest, contact.ErrInvalidJSON.Error())

		name, number := storedContact(t, id)
		if name != "Keisari" || number != "+123456789" {
			t.Errorf("contact changed: got %q %q", name, number)
		}
	})

	t.Run("create with a whitespace-only name returns 400 and stores nothing", func(t *testing.T) {
		truncate(t)

		response := sendJSON(t, http.MethodPost, testServer.URL+"/contacts", `{"name":"   ","number":"+123456789"}`)
		defer response.Body.Close()

		assertErrorBody(t, response, http.StatusBadRequest, contact.ErrInvalidRequest.Error())
		if n := countRows(t, `SELECT count(*) FROM contacts`); n != 0 {
			t.Errorf("contacts stored: got %d, want 0", n)
		}
	})

	t.Run("update with a whitespace-only name returns 400 and leaves the contact unchanged", func(t *testing.T) {
		truncate(t)
		id := mustCreateContact(t, "Keisari", "+123456789")

		response := sendJSON(t, http.MethodPut, fmt.Sprintf("%s/contacts/%s", testServer.URL, id),
			`{"name":"   ","number":"+9999"}`)
		defer response.Body.Close()

		assertErrorBody(t, response, http.StatusBadRequest, contact.ErrInvalidRequest.Error())

		name, number := storedContact(t, id)
		if name != "Keisari" || number != "+123456789" {
			t.Errorf("contact changed: got %q %q", name, number)
		}
	})

	t.Run("create with a illegal number returns 400 and stores nothing", func(t *testing.T) {
		truncate(t)

		response := sendJSON(t, http.MethodPost, testServer.URL+"/contacts", `{"name":"   ","number":"+123456789123456789"}`)
		defer response.Body.Close()

		assertErrorBody(t, response, http.StatusBadRequest, contact.ErrInvalidRequest.Error())
		if n := countRows(t, `SELECT count(*) FROM contacts`); n != 0 {
			t.Errorf("contacts stored: got %d, want 0", n)
		}
	})

	t.Run("update with a illegal number returns 400 and leaves the contact unchanged", func(t *testing.T) {
		truncate(t)
		id := mustCreateContact(t, "Keisari", "+123456789")

		response := sendJSON(t, http.MethodPut, fmt.Sprintf("%s/contacts/%s", testServer.URL, id),
			`{"name":"K","number":"+9"}`)
		defer response.Body.Close()

		assertErrorBody(t, response, http.StatusBadRequest, contact.ErrInvalidRequest.Error())

		name, number := storedContact(t, id)
		if name != "Keisari" || number != "+123456789" {
			t.Errorf("contact changed: got %q %q", name, number)
		}
	})

	t.Run("create stores the trimmed name and the E.164 number", func(t *testing.T) {
		truncate(t)

		response := sendJSON(t, http.MethodPost, testServer.URL+"/contacts",
			`{"name":"  Alice  ","number":" +358 40\u2013123 4567 "}`)
		defer response.Body.Close()

		assertStatus(t, response, http.StatusCreated)
		assertJSONContentType(t, response)

		name, number := storedContact(t, createdID(t, response))
		if name != "Alice" || number != "+358401234567" {
			t.Errorf("stored: got %q %q, want Alice +358401234567", name, number)
		}
	})

	t.Run("update stores the trimmed name and the E.164 number", func(t *testing.T) {
		truncate(t)
		id := mustCreateContact(t, "Keisari", "+123456789")

		response := sendJSON(t, http.MethodPut, fmt.Sprintf("%s/contacts/%s", testServer.URL, id),
			`{"name":"  Bob  ","number":" +358 40\u2013999 9999 "}`)
		defer response.Body.Close()

		assertStatus(t, response, http.StatusOK)
		assertJSONContentType(t, response)

		var c contact.Contact
		err := json.NewDecoder(response.Body).Decode(&c)
		if err != nil {
			t.Fatalf("decode: %v", err)
		}
		if c.Name != "Bob" || c.Number != "+358409999999" {
			t.Errorf("returned: got %q %q, want Bob +358409999999", c.Name, c.Number)
		}

		name, number := storedContact(t, id)
		if name != "Bob" || number != "+358409999999" {
			t.Errorf("stored: got %q %q, want Bob +358409999999", name, number)
		}
	})

	t.Run("max-length name and number fit the DB columns intact", func(t *testing.T) {
		truncate(t)
		wantName := strings.Repeat("\u00e4", validate.MaxNameLength)
		wantNumber := "+" + strings.Repeat("1", validate.MaxNumberDigits)

		response := sendJSON(t, http.MethodPost, testServer.URL+"/contacts",
			fmt.Sprintf(`{"name":%q,"number":%q}`, wantName, wantNumber))
		defer response.Body.Close()

		assertStatus(t, response, http.StatusCreated)
		assertJSONContentType(t, response)

		name, number := storedContact(t, createdID(t, response))
		if name != wantName {
			t.Errorf("stored name: got %d runes, want %d", len([]rune(name)), validate.MaxNameLength)
		}
		if number != wantNumber {
			t.Errorf("stored number: got %q, want %q", number, wantNumber)
		}
	})
}

/* TESTS END */
