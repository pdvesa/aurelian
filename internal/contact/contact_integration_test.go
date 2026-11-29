//go:build integration

package contact_test

import (
	"aurelian/internal/contact"
	"aurelian/internal/logging"
	"aurelian/internal/testutil"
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
	- phone numbers are basically not verified at all
	- make func to do some phonenumber sanitychecks and unit_test it
	- error json not tested
	- likely should have used some testing library :)
	- add test for half updates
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

const defaultSenderID = "11111111-1111-1111-1111-111111111111"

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

		var id uuid.UUID
		err = json.NewDecoder(response.Body).Decode(&id)
		if err != nil {
			t.Fatalf("decode id: %v", err)
		}
		if id == uuid.Nil {
			t.Error("non-nil UUID expected")
		}
	})

	t.Run("empty name returns 400", func(t *testing.T) {
		body := `{"name":"","number":"+123456789"}`
		response, err := http.Post(testServer.URL+"/contacts", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusBadRequest)
	})

	t.Run("empty number returns 400", func(t *testing.T) {
		body := `{"name":"Keisari","number":""}`
		response, err := http.Post(testServer.URL+"/contacts", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusBadRequest)
	})

	t.Run("name exceeds max length returns 400", func(t *testing.T) {
		name := strings.Repeat("a", contact.MaxUsernameLength+1)
		body := fmt.Sprintf(`{"name":"%s","number":"+123456789"}`, name)
		response, err := http.Post(testServer.URL+"/contacts", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusBadRequest)
	})

	t.Run("number exceeds max length returns 400", func(t *testing.T) {
		number := strings.Repeat("1", contact.MaxPhonenumberLength+1)
		body := fmt.Sprintf(`{"name":"Keisari","number":"%s"}`, number)
		response, err := http.Post(testServer.URL+"/contacts", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusBadRequest)
	})

	t.Run("missing name returns 400", func(t *testing.T) {
		body := `{"number":"+123456789"}`
		response, err := http.Post(testServer.URL+"/contacts", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusBadRequest)
	})

	t.Run("missing number returns 400", func(t *testing.T) {
		body := `{"name":"Keisari"}`
		response, err := http.Post(testServer.URL+"/contacts", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusBadRequest)
	})

	t.Run("malformed JSON returns 400", func(t *testing.T) {
		response, err := http.Post(testServer.URL+"/contacts", "application/json", strings.NewReader(`{not json}`))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusBadRequest)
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

		assertStatus(t, response, http.StatusNotFound)
	})

	t.Run("invalid UUID returns 400", func(t *testing.T) {
		response, err := http.Get(testServer.URL + "/contacts/invalid-uuid")
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusBadRequest)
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

		assertStatus(t, response, http.StatusNotFound)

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

		assertStatus(t, response, http.StatusNotFound)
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

		assertStatus(t, response, http.StatusBadRequest)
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

		assertStatus(t, response, http.StatusNotFound)
	})

	t.Run("empty name returns 400", func(t *testing.T) {
		truncate(t)

		id := mustCreateContact(t, "Keisari", "+123456789")
		body := `{"name":"","number":"+9999"}`

		request, err := http.NewRequest(http.MethodPut, fmt.Sprintf("%s/contacts/%s", testServer.URL, id), strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/json")

		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}

		assertStatus(t, response, http.StatusBadRequest)

		response.Body.Close()

		response, err = http.Get(fmt.Sprintf("%s/contacts/%s", testServer.URL, id))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusOK)

		// check if half overwrites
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

	t.Run("empty number returns 400", func(t *testing.T) {
		truncate(t)

		id := mustCreateContact(t, "Keisari", "+123456789")
		body := `{"name":"Apina","number":""}`

		request, err := http.NewRequest(http.MethodPut, fmt.Sprintf("%s/contacts/%s", testServer.URL, id), strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/json")

		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}

		assertStatus(t, response, http.StatusBadRequest)

		response.Body.Close()

		response, err = http.Get(fmt.Sprintf("%s/contacts/%s", testServer.URL, id))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusOK)

		// check if half overwrites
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

		assertStatus(t, response, http.StatusBadRequest)
	})

	t.Run("malformed JSON returns 400", func(t *testing.T) {
		truncate(t)

		id := mustCreateContact(t, "Keisari", "+123456789")

		request, err := http.NewRequest(http.MethodPut, fmt.Sprintf("%s/contacts/%s", testServer.URL, id), strings.NewReader(`{not json}`))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/json")

		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusBadRequest)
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

		assertStatus(t, response, http.StatusNotFound)
	})

	t.Run("invalid UUID returns 400", func(t *testing.T) {
		truncate(t)

		response, err := http.Get(testServer.URL + "/contacts/invalid-uuid/groups")
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusBadRequest)
	})
}

/* TESTS END */
