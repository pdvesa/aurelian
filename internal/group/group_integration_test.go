//go:build integration

package group_test

import (
	"aurelian/internal/group"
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

	repo := group.NewPGXRepository(pool, log)
	svc := group.NewService(repo, log)
	h := group.NewHandler(svc, log)

	mux := http.NewServeMux()

	mux.HandleFunc("POST /groups", h.CreateGroup)
	mux.HandleFunc("GET /groups", h.ListGroup)
	mux.HandleFunc("GET /groups/{id}", h.FindGroup)
	mux.HandleFunc("DELETE /groups/{id}", h.DeleteGroup)
	mux.HandleFunc("PUT /groups/{id}", h.UpdateGroup)
	mux.HandleFunc("POST /groups/{groupId}/contacts/{contactId}", h.AddContact)
	mux.HandleFunc("DELETE /groups/{groupId}/contacts/{contactId}", h.RemoveContact)
	mux.HandleFunc("GET /groups/{id}/contacts", h.ListContact)

	testServer = httptest.NewServer(mux)

	status := m.Run()

	testPool.Close()
	testServer.Close()

	os.Exit(status)
}

/* HELPERS */

func truncate(t *testing.T) {
	t.Helper()
	testutil.Truncate(t, testPool, "contact_groups")
}

func truncateContacts(t *testing.T) {
	t.Helper()
	testutil.Truncate(t, testPool, "contacts")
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

func TestCreateGroup(t *testing.T) {
	truncate(t)
	truncateContacts(t)

	t.Run("valid request returns 201 and UUID", func(t *testing.T) {
		body := fmt.Sprintf(`{"sender_id":"%s","name":"VIP"}`, defaultSenderID)
		response, err := http.Post(testServer.URL+"/groups", "application/json", strings.NewReader(body))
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
		body := fmt.Sprintf(`{"sender_id":"%s","name":""}`, defaultSenderID)
		response, err := http.Post(testServer.URL+"/groups", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusBadRequest)
	})

	t.Run("name exceeds max length returns 400", func(t *testing.T) {
		name := strings.Repeat("a", group.MaxUsernameLength+1)
		body := fmt.Sprintf(`{"sender_id":"%s","name":"%s"}`, defaultSenderID, name)
		response, err := http.Post(testServer.URL+"/groups", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusBadRequest)
	})

	t.Run("nil sender_id returns 400", func(t *testing.T) {
		body := `{"sender_id":"00000000-0000-0000-0000-000000000000","name":"VIP"}`
		response, err := http.Post(testServer.URL+"/groups", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusBadRequest)
	})

	t.Run("non-existent sender_id returns 400", func(t *testing.T) {
		body := fmt.Sprintf(`{"sender_id":"%s","name":"VIP"}`, uuid.New())
		response, err := http.Post(testServer.URL+"/groups", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusBadRequest)
	})

	t.Run("missing sender_id returns 400", func(t *testing.T) {
		body := `{"name":"VIP"}`
		response, err := http.Post(testServer.URL+"/groups", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusBadRequest)
	})

	t.Run("missing name returns 400", func(t *testing.T) {
		body := fmt.Sprintf(`{"sender_id":"%s"}`, defaultSenderID)
		response, err := http.Post(testServer.URL+"/groups", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusBadRequest)
	})

	t.Run("malformed JSON returns 400", func(t *testing.T) {
		response, err := http.Post(testServer.URL+"/groups", "application/json", strings.NewReader(`{not json}`))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusBadRequest)
	})
}

func TestListGroup(t *testing.T) {
	truncate(t)

	t.Run("empty table returns 200 and empty array", func(t *testing.T) {
		response, err := http.Get(testServer.URL + "/groups")
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusOK)

		var groups []group.Group
		err = json.NewDecoder(response.Body).Decode(&groups)
		if err != nil {
			t.Fatalf("decode: %v", err)
		}

		if len(groups) != 0 {
			t.Errorf("empty slice expected, got %d groups", len(groups))
		}

		if groups == nil {
			t.Errorf("empty slice expected, got nil")
		}
	})

	t.Run("returns 200 and all groups ascending by name", func(t *testing.T) {
		mustCreateGroup(t, "Simpanssit")
		mustCreateGroup(t, "Apinat")
		mustCreateGroup(t, "Banaanit")

		response, err := http.Get(testServer.URL + "/groups")
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusOK)

		var groups []group.Group
		err = json.NewDecoder(response.Body).Decode(&groups)
		if err != nil {
			t.Fatalf("decode: %v", err)
		}

		if len(groups) != 3 {
			t.Fatalf("3 groups expected, got %d", len(groups))
		}

		correct := []string{"Apinat", "Banaanit", "Simpanssit"}
		for i, name := range correct {
			if groups[i].ID == uuid.Nil {
				t.Errorf("group %d uuid is nil", i)
			}

			if groups[i].Name != name {
				t.Errorf("group %d name: got %q, want %q", i, groups[i].Name, name)
			}
		}
	})
}

func TestFindGroup(t *testing.T) {
	truncate(t)

	t.Run("existing group returns 200 and full group", func(t *testing.T) {
		id := mustCreateGroup(t, "VIP")

		response, err := http.Get(fmt.Sprintf("%s/groups/%s", testServer.URL, id))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusOK)

		var g group.Group
		err = json.NewDecoder(response.Body).Decode(&g)
		if err != nil {
			t.Fatalf("decode: %v", err)
		}

		if g.ID != id {
			t.Errorf("id: got %v, want %v", g.ID, id)
		}

		if g.Name != "VIP" {
			t.Errorf("name: got %q, want %q", g.Name, "VIP")
		}
	})

	t.Run("non-existent UUID returns 404", func(t *testing.T) {
		response, err := http.Get(fmt.Sprintf("%s/groups/%s", testServer.URL, uuid.New()))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusNotFound)
	})

	t.Run("invalid UUID returns 400", func(t *testing.T) {
		response, err := http.Get(testServer.URL + "/groups/invalid-uuid")
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusBadRequest)
	})
}

func TestDeleteGroup(t *testing.T) {
	truncate(t)

	t.Run("existing group returns 204 and is deleted", func(t *testing.T) {
		id := mustCreateGroup(t, "VIP")

		request, err := http.NewRequest(http.MethodDelete, fmt.Sprintf("%s/groups/%s", testServer.URL, id), nil)
		if err != nil {
			t.Fatal(err)
		}

		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}

		assertStatus(t, response, http.StatusNoContent)
		response.Body.Close()

		response, err = http.Get(fmt.Sprintf("%s/groups/%s", testServer.URL, id))
		if err != nil {
			t.Fatal(err)
		}
		assertStatus(t, response, http.StatusNotFound)
		response.Body.Close()
	})

	t.Run("non-existent UUID returns 404", func(t *testing.T) {
		request, err := http.NewRequest(http.MethodDelete, fmt.Sprintf("%s/groups/%s", testServer.URL, uuid.New()), nil)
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
		request, err := http.NewRequest(http.MethodDelete, testServer.URL+"/groups/invalid-uuid", nil)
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

func TestUpdateGroup(t *testing.T) {
	truncate(t)

	t.Run("valid request returns 200 and updated group", func(t *testing.T) {
		id := mustCreateGroup(t, "VIP")
		body := `{"name":"Bonobolauma"}`

		request, err := http.NewRequest(http.MethodPut, fmt.Sprintf("%s/groups/%s", testServer.URL, id), strings.NewReader(body))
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

		var g group.Group
		err = json.NewDecoder(response.Body).Decode(&g)
		if err != nil {
			t.Fatalf("decode: %v", err)
		}

		if g.ID != id {
			t.Errorf("id: got %v, want %v", g.ID, id)
		}
		if g.Name != "Bonobolauma" {
			t.Errorf("name: got %q, want %q", g.Name, "Bonobolauma")
		}
	})

	t.Run("non-existent UUID returns 404", func(t *testing.T) {
		truncate(t)

		body := `{"name":"EVVK"}`

		request, err := http.NewRequest(http.MethodPut, fmt.Sprintf("%s/groups/%s", testServer.URL, uuid.New()), strings.NewReader(body))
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

	t.Run("empty name returns 400 and group is not modified", func(t *testing.T) {
		truncate(t)

		id := mustCreateGroup(t, "VIP")
		body := `{"name":""}`

		request, err := http.NewRequest(http.MethodPut, fmt.Sprintf("%s/groups/%s", testServer.URL, id), strings.NewReader(body))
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

		response, err = http.Get(fmt.Sprintf("%s/groups/%s", testServer.URL, id))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusOK)

		var g group.Group
		err = json.NewDecoder(response.Body).Decode(&g)
		if err != nil {
			t.Fatalf("decode: %v", err)
		}

		if g.ID != id {
			t.Errorf("id: got %v, want %v", g.ID, id)
		}

		if g.Name != "VIP" {
			t.Errorf("name: got %q, want %q", g.Name, "VIP")
		}
	})

	t.Run("name exceeds max length returns 400", func(t *testing.T) {
		truncate(t)

		id := mustCreateGroup(t, "VIP")
		name := strings.Repeat("a", group.MaxUsernameLength+1)
		body := fmt.Sprintf(`{"name":"%s"}`, name)

		request, err := http.NewRequest(http.MethodPut, fmt.Sprintf("%s/groups/%s", testServer.URL, id), strings.NewReader(body))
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

	t.Run("invalid UUID returns 400", func(t *testing.T) {
		truncate(t)

		body := `{"name":"VIP"}`

		request, err := http.NewRequest(http.MethodPut, testServer.URL+"/groups/invalid-uuid", strings.NewReader(body))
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

		id := mustCreateGroup(t, "VIP")

		request, err := http.NewRequest(http.MethodPut, fmt.Sprintf("%s/groups/%s", testServer.URL, id), strings.NewReader(`{not json}`))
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

func TestAddContact(t *testing.T) {
	truncate(t)

	t.Run("valid request returns 204", func(t *testing.T) {
		groupID := mustCreateGroup(t, "VIP")
		contactID := mustCreateContact(t, "Keisari", "+123456789")

		request, err := http.NewRequest(http.MethodPost,
			fmt.Sprintf("%s/groups/%s/contacts/%s", testServer.URL, groupID, contactID), nil)
		if err != nil {
			t.Fatal(err)
		}

		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusNoContent)
	})

	t.Run("non-existent group returns 404", func(t *testing.T) {
		truncate(t)

		contactID := mustCreateContact(t, "Keisari", "+123456789")

		request, err := http.NewRequest(http.MethodPost,
			fmt.Sprintf("%s/groups/%s/contacts/%s", testServer.URL, uuid.New(), contactID), nil)
		if err != nil {
			t.Fatal(err)
		}

		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		// TODO: non-existent group and non-existent contact both return ErrNonExisting
		// cannot differ which FK constraint failed
		assertStatus(t, response, http.StatusNotFound)
	})

	t.Run("non-existent contact returns 404", func(t *testing.T) {
		truncate(t)

		groupID := mustCreateGroup(t, "Eläintarha")

		request, err := http.NewRequest(http.MethodPost,
			fmt.Sprintf("%s/groups/%s/contacts/%s", testServer.URL, groupID, uuid.New()), nil)
		if err != nil {
			t.Fatal(err)
		}

		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		// TODO: same as above
		assertStatus(t, response, http.StatusNotFound)
	})

	t.Run("invalid group UUID returns 400", func(t *testing.T) {
		truncate(t)

		request, err := http.NewRequest(http.MethodPost,
			fmt.Sprintf("%s/groups/invalid-uuid/contacts/%s", testServer.URL, uuid.New()), nil)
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

	t.Run("invalid contact UUID returns 400", func(t *testing.T) {
		truncate(t)

		groupID := mustCreateGroup(t, "Jääkarhujen_hyljepaikka_arvostelut")

		request, err := http.NewRequest(http.MethodPost,
			fmt.Sprintf("%s/groups/%s/contacts/invalid-uuid", testServer.URL, groupID), nil)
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

func TestRemoveContact(t *testing.T) {
	truncate(t)
	truncateContacts(t)

	t.Run("existing membership returns 204 and contact is removed from group", func(t *testing.T) {
		groupID := mustCreateGroup(t, "VIP")
		contactID := mustCreateContact(t, "Keisari", "+123456789")
		mustInsertGroupMembership(t, groupID, contactID)

		request, err := http.NewRequest(http.MethodDelete,
			fmt.Sprintf("%s/groups/%s/contacts/%s", testServer.URL, groupID, contactID), nil)
		if err != nil {
			t.Fatal(err)
		}

		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		assertStatus(t, response, http.StatusNoContent)
		response.Body.Close()

		response, err = http.Get(fmt.Sprintf("%s/groups/%s/contacts", testServer.URL, groupID))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusOK)

		var contacts []group.ContactDTO
		err = json.NewDecoder(response.Body).Decode(&contacts)
		if err != nil {
			t.Fatalf("decode: %v", err)
		}

		if len(contacts) != 0 {
			t.Errorf("expected empty slice, got %d contacts", len(contacts))
		}
	})

	t.Run("non-existent membership returns 404 and group is untouched", func(t *testing.T) {
		truncate(t)
		truncateContacts(t)

		groupID := mustCreateGroup(t, "VIP")
		contactID := mustCreateContact(t, "Keisari", "+123456789")

		request, err := http.NewRequest(http.MethodDelete,
			fmt.Sprintf("%s/groups/%s/contacts/%s", testServer.URL, groupID, contactID), nil)
		if err != nil {
			t.Fatal(err)
		}

		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		assertStatus(t, response, http.StatusNotFound)
		response.Body.Close()

		response, err = http.Get(fmt.Sprintf("%s/groups/%s", testServer.URL, groupID))
		if err != nil {
			t.Fatal(err)
		}
		assertStatus(t, response, http.StatusOK)
		response.Body.Close()
	})

	t.Run("invalid group UUID returns 400", func(t *testing.T) {
		truncate(t)
		truncateContacts(t)

		request, err := http.NewRequest(http.MethodDelete,
			fmt.Sprintf("%s/groups/invalid-uuid/contacts/%s", testServer.URL, uuid.New()), nil)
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

	t.Run("invalid contact UUID returns 400", func(t *testing.T) {
		truncate(t)
		truncateContacts(t)

		groupID := mustCreateGroup(t, "Banaani")

		request, err := http.NewRequest(http.MethodDelete,
			fmt.Sprintf("%s/groups/%s/contacts/invalid-uuid", testServer.URL, groupID), nil)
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

func TestListContactsForGroup(t *testing.T) {
	truncate(t)
	truncateContacts(t)

	t.Run("group with no contacts returns 200 and empty array", func(t *testing.T) {
		groupID := mustCreateGroup(t, "VIP")

		response, err := http.Get(fmt.Sprintf("%s/groups/%s/contacts", testServer.URL, groupID))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusOK)

		var contacts []group.ContactDTO
		err = json.NewDecoder(response.Body).Decode(&contacts)
		if err != nil {
			t.Fatalf("decode: %v", err)
		}

		if len(contacts) != 0 {
			t.Errorf("expected empty slice, got %d contacts", len(contacts))
		}

		if contacts == nil {
			t.Errorf("empty slice expected, got nil")
		}
	})

	t.Run("group with contacts returns 200 and contacts ascending by name", func(t *testing.T) {
		truncate(t)
		truncateContacts(t)

		groupID := mustCreateGroup(t, "VIP")
		contactID1 := mustCreateContact(t, "Gorilla", "+1111")
		contactID2 := mustCreateContact(t, "Apina", "+2222")
		mustInsertGroupMembership(t, groupID, contactID1)
		mustInsertGroupMembership(t, groupID, contactID2)

		response, err := http.Get(fmt.Sprintf("%s/groups/%s/contacts", testServer.URL, groupID))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusOK)

		var contacts []group.ContactDTO
		err = json.NewDecoder(response.Body).Decode(&contacts)
		if err != nil {
			t.Fatalf("decode: %v", err)
		}

		if len(contacts) != 2 {
			t.Fatalf("expected 2 contacts, got %d", len(contacts))
		}

		if contacts[0].ID != contactID2 {
			t.Errorf("contact id: got %v, want %v", contacts[0].ID, contactID2)
		}
		if contacts[1].ID != contactID1 {
			t.Errorf("contact id: got %v, want %v", contacts[1].ID, contactID1)
		}
		if contacts[0].Name != "Apina" {
			t.Errorf("contact name: got %q, want %q", contacts[0].Name, "Apina")
		}
		if contacts[1].Name != "Gorilla" {
			t.Errorf("contact name: got %q, want %q", contacts[1].Name, "Gorilla")
		}
	})

	t.Run("non-existent group returns 404", func(t *testing.T) {
		truncate(t)
		truncateContacts(t)

		response, err := http.Get(fmt.Sprintf("%s/groups/%s/contacts", testServer.URL, uuid.New()))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusNotFound)
	})

	t.Run("invalid UUID returns 400", func(t *testing.T) {
		truncate(t)
		truncateContacts(t)

		response, err := http.Get(testServer.URL + "/groups/invalid-uuid/contacts")
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()

		assertStatus(t, response, http.StatusBadRequest)
	})
}

/* TESTS END */
