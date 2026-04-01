package contact

import (
	"aurelian/internal/logging"
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
)

const (
	MaxPhonenumberLength = 30  // from migrations
	MaxUsernameLength    = 255 // from migrations
)

type handler struct {
	svc service
	log logging.Logger
}

func NewHandler(s service, l logging.Logger) *handler {
	if s == nil || l == nil {
		panic("i hate you")
	} // could use default logger if nil

	return &handler{
		svc: s,
		log: l,
	}
}

// TODO MIDDLEWARE ERROR LOGGER TO UNIFY ERROR HANDLING AND SEND JSON
// ALSO THINK ABOUT WHERE AND WHEN YOU LOG ERRORS AND WHAT TO PROPAGATE
func (h *handler) CreateContact(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	var req CreateContactRequest
	err := json.NewDecoder(r.Body).Decode(&req)
	if err != nil {
		h.log.Error("failed to decode request body", "err", err)
		http.Error(w, "invalid json body", http.StatusBadRequest)
		return
	}

	// very basic input check, expand and move (or use lib)
	if req.Name == "" ||
		req.Number == "" ||
		len(req.Name) > MaxUsernameLength ||
		len(req.Number) > MaxPhonenumberLength {
		h.log.Error("invalid request create contact request")
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}

	contact, err := h.svc.createContact(r.Context(), req)
	if err != nil {
		// differ errors, currently 500 by far most likely here
		h.log.Error("failed to create a contact", "error", err)
		http.Error(w, "failed to create a contact", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	err = json.NewEncoder(w).Encode(contact.ID) // just return id
	if err != nil {
		h.log.Error("failed to encode json", "error", err)
	}
}

func (h *handler) ListContact(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	contacts, err := h.svc.listContact(r.Context())
	if err != nil {
		// differ errors, currently 500 by far most likely here
		h.log.Error("failed to list contacts", "error", err)
		http.Error(w, "failed to list contacts", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	err = json.NewEncoder(w).Encode(contacts)
	if err != nil {
		h.log.Error("failed to encode json", "error", err)
	}
}

func (h *handler) FindContact(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	unparsedID := r.PathValue("id")
	if unparsedID == "" {
		// i guess we really cant even come here
		h.log.Error("no contact_id")
		http.Error(w, "no contact_id", http.StatusBadRequest)
		return
	}

	id, err := uuid.Parse(unparsedID)
	if err != nil {
		h.log.Error("invalid contact_id", "err", err)
		http.Error(w, "invalid contact_id", http.StatusBadRequest)
		return
	}

	contact, err := h.svc.findContact(r.Context(), id)
	if err != nil {
		// differ errors, here not found by far most common
		h.log.Error("failed to find contact", "id", id, "error", err)
		http.Error(w, "failed to find contact", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	err = json.NewEncoder(w).Encode(contact)
	if err != nil {
		h.log.Error("failed to encode json", "error", err)
	}
}

func (h *handler) DeleteContact(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	unparsedID := r.PathValue("id")
	if unparsedID == "" {
		// i guess we really cant even come here
		h.log.Error("no contact_id")
		http.Error(w, "no contact_id", http.StatusBadRequest)
		return
	}

	id, err := uuid.Parse(unparsedID)
	if err != nil {
		h.log.Error("invalid contact_id", "err", err)
		http.Error(w, "invalid contact_id", http.StatusBadRequest)
		return
	}

	err = h.svc.deleteContact(r.Context(), id)
	if err != nil {
		// differ errors, here not found by far most common
		h.log.Error("failed to delete contact", "id", id, "err", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) UpdateContact(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	unparsedID := r.PathValue("id")
	if unparsedID == "" {
		// i guess we really cant even come here
		h.log.Error("no contact")
		http.Error(w, "no contact", http.StatusBadRequest)
		return
	}

	id, err := uuid.Parse(unparsedID)
	if err != nil {
		h.log.Error("invalid contact", "err", err)
		http.Error(w, "invalid contact", http.StatusBadRequest)
		return
	}

	var req UpdateContactRequest
	err = json.NewDecoder(r.Body).Decode(&req)
	if err != nil {
		h.log.Error("failed to decode request body", "err", err)
		http.Error(w, "invalid json body", http.StatusBadRequest)
		return
	}

	// very basic input check, expand and move (or use lib)
	if req.Name == "" ||
		req.Number == "" ||
		len(req.Name) > MaxUsernameLength ||
		len(req.Number) > MaxPhonenumberLength {
		h.log.Error("invalid request update contact request")
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}

	contact, err := h.svc.updateContact(r.Context(), id, req)
	if err != nil {
		// differ errors, here not found by far most common
		h.log.Error("failed to update the contact", "id", id, "error", err)
		http.Error(w, "failed to update the contact", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	err = json.NewEncoder(w).Encode(contact)
	if err != nil {
		h.log.Error("failed to encode json", "error", err)
	}
}

func (h *handler) ListGroup(w http.ResponseWriter, r *http.Request) {
}
