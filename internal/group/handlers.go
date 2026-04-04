// Package group placeholder
package group

import (
	"aurelian/internal/logging"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/google/uuid"
)

const (
	MaxUsernameLength = 255 // from migrations
)

type handler struct {
	svc service
	log logging.Logger
}

// dont know where these will be yet
// error method for this will return the wrapped error string
type GroupError struct {
	Status  int
	Err     string
	Details string
}

func (e *GroupError) Error() string {
	return e.Err
}

func NewError(status int, message string, details string) *GroupError {
	return &GroupError{
		Status:  status,
		Err:     message,
		Details: details,
	}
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

func (h *handler) CreateGroup(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	var req CreateGroupRequest
	err := json.NewDecoder(r.Body).Decode(&req)
	if err != nil {
		h.log.Error("failed to decode request body", "err", err)
		http.Error(w, "invalid json body", http.StatusBadRequest)
		return
	}

	// very basic input checks, expand and move (or use lib)
	// uuid package basically verifies at decoding
	if req.Name == "" ||
		len(req.Name) > MaxUsernameLength {
		h.log.Error("invalid request create group request")
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}

	group, err := h.svc.createGroup(r.Context(), req)
	if err != nil {
		// gazillion diffirent reasons
		h.log.Error("failed to create a group", "error", err)
		http.Error(w, "failed to create a group", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	err = json.NewEncoder(w).Encode(group.ID) // just return id
	if err != nil {
		h.log.Error("failed to encode json", "error", err)
	}
}

func (h *handler) ListGroup(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	groups, err := h.svc.listGroup(r.Context())
	// TODO differentiate errors
	if err != nil {
		h.log.Error("failed to list groups", "error", err)
		http.Error(w, "failed to list groups", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	err = json.NewEncoder(w).Encode(groups)
	if err != nil {
		h.log.Error("failed to encode json", "error", err)
	}
}

func (h *handler) FindGroup(w http.ResponseWriter, r *http.Request) error {
	h.log.Debug("first handler call")
	defer r.Body.Close()

	unparsedID := r.PathValue("id")
	if unparsedID == "" {
		// h.log.Error("no group_id")
		// http.Error(w, "no group_id", http.StatusBadRequest)
		return fmt.Errorf("no group_id")
	}

	id, err := uuid.Parse(unparsedID)
	if err != nil {
		// h.log.Error("invalid group_id", "err", err)
		// http.Error(w, "invalid group_id", http.StatusBadRequest)
		return NewError(http.StatusBadRequest, err.Error(), "")
	}

	group, err := h.svc.findGroup(r.Context(), id)
	if err != nil {
		// differ errors, here not found by far most common
		// h.log.Error("failed to find group", "id", id, "error", err)
		// http.Error(w, "failed to find group", http.StatusInternalServerError)
		return NewError(http.StatusBadRequest, err.Error(), "")
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	err = json.NewEncoder(w).Encode(group)
	if err != nil {
		h.log.Error("failed to encode json", "error", err)
	}
	return nil
}

func (h *handler) DeleteGroup(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	unparsedID := r.PathValue("id")
	if unparsedID == "" {
		h.log.Error("no group_id")
		http.Error(w, "no group_id", http.StatusBadRequest)
		return
	}

	id, err := uuid.Parse(unparsedID)
	if err != nil {
		h.log.Error("invalid group_id", "err", err)
		http.Error(w, "invalid group_id", http.StatusBadRequest)
		return
	}

	err = h.svc.deleteGroup(r.Context(), id)
	if err != nil {
		// differ errors, here not found by far most common
		h.log.Error("failed to delete group", "id", id, "err", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) UpdateGroup(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	unparsedID := r.PathValue("id")
	if unparsedID == "" {
		h.log.Error("no group_id")
		http.Error(w, "no group_id", http.StatusBadRequest)
		return
	}

	id, err := uuid.Parse(unparsedID)
	if err != nil {
		h.log.Error("invalid group_id", "err", err)
		http.Error(w, "invalid group_id", http.StatusBadRequest)
		return
	}

	var req UpdateGroupRequest
	err = json.NewDecoder(r.Body).Decode(&req)
	if err != nil {
		h.log.Error("failed to decode request body", "err", err)
		http.Error(w, "invalid json body", http.StatusBadRequest)
		return
	}

	if req.Name == "" ||
		len(req.Name) > MaxUsernameLength {
		h.log.Error("invalid request update group request")
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}

	group, err := h.svc.updateGroup(r.Context(), id, req)
	if err != nil {
		// differ errors, here not found by far most common
		h.log.Error("failed to update the group", "id", id, "error", err)
		http.Error(w, "failed to update the group", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	err = json.NewEncoder(w).Encode(group)
	if err != nil {
		h.log.Error("failed to encode json", "error", err)
	}
}
