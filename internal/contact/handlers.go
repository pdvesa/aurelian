// Package contact PLACEHOLDER for static
package contact

import (
	"aurelian/internal/logging"
	"encoding/json"
	"errors"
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

func (h *handler) CreateContact(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	var req CreateContactRequest
	err := json.NewDecoder(r.Body).Decode(&req)
	if err != nil {
		h.handleError(w, errors.Join(ErrInvalidJSON, err))
		return
	}

	// very basic input check, expand and move (or use lib)
	if req.Name == "" ||
		req.Number == "" ||
		len(req.Name) > MaxUsernameLength ||
		len(req.Number) > MaxPhonenumberLength {
		h.handleError(w, ErrInvalidRequest)
		return
	}

	contact, err := h.svc.createContact(r.Context(), req)
	if err != nil {
		h.handleError(w, err)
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
		h.handleError(w, err)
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

	id, err := uuid.Parse(unparsedID)
	if err != nil {
		h.handleError(w, errors.Join(ErrInvalidContactID, err))
		return
	}

	contact, err := h.svc.findContact(r.Context(), id)
	if err != nil {
		h.handleError(w, err)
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

	id, err := uuid.Parse(unparsedID)
	if err != nil {
		h.handleError(w, errors.Join(ErrInvalidContactID, err))
		return
	}

	err = h.svc.deleteContact(r.Context(), id)
	if err != nil {
		h.handleError(w, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) UpdateContact(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	unparsedID := r.PathValue("id")

	id, err := uuid.Parse(unparsedID)
	if err != nil {
		h.handleError(w, errors.Join(ErrInvalidContactID, err))
		return
	}

	var req UpdateContactRequest
	err = json.NewDecoder(r.Body).Decode(&req)
	if err != nil {
		h.handleError(w, errors.Join(ErrInvalidJSON, err))
		return
	}

	// very basic input check, expand and move (or use lib)
	if req.Name == "" ||
		req.Number == "" ||
		len(req.Name) > MaxUsernameLength ||
		len(req.Number) > MaxPhonenumberLength {
		h.handleError(w, ErrInvalidRequest)
		return
	}

	contact, err := h.svc.updateContact(r.Context(), id, req)
	if err != nil {
		h.handleError(w, err)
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
	defer r.Body.Close()

	unparsedID := r.PathValue("id")

	id, err := uuid.Parse(unparsedID)
	if err != nil {
		h.handleError(w, errors.Join(ErrInvalidContactID, err))
		return
	}

	groups, err := h.svc.listGroup(r.Context(), id)
	if err != nil {
		h.handleError(w, err)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	err = json.NewEncoder(w).Encode(groups)
	if err != nil {
		h.log.Error("failed to encode json", "error", err)
	}
}
