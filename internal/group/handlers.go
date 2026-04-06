// Package group placeholder
package group

import (
	"aurelian/internal/logging"
	"encoding/json"
	"errors"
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

	// dependent on definition of request in service, dont like it
	var req CreateGroupRequest
	err := json.NewDecoder(r.Body).Decode(&req)
	if err != nil {
		// i dont really like this, esp print output
		// also i wanted to have the handle in return in case handlers will return errors in future
		// maybe make it struct
		// then could make handlers return error interface
		// could also make separate errors functions
		// makes it more garbage because some handling is here and some in service
		// also in this specific case it could also be that uuid was faulty
		h.handleError(w, errors.Join(ErrInvalidJSON, err))
		return
	}

	// very basic input checks, expand and move (or use lib)
	// uuid package basically verifies at decoding
	if req.Name == "" ||
		len(req.Name) > MaxUsernameLength {
		h.handleError(w, ErrInvalidRequest)
		return
	}

	group, err := h.svc.createGroup(r.Context(), req)
	if err != nil {
		h.handleError(w, err)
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

func (h *handler) FindGroup(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	unparsedID := r.PathValue("id")

	id, err := uuid.Parse(unparsedID)
	if err != nil {
		h.handleError(w, errors.Join(ErrInvalidGroupID, err))
		return
	}

	group, err := h.svc.findGroup(r.Context(), id)
	if err != nil {
		h.handleError(w, err)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	err = json.NewEncoder(w).Encode(group)
	if err != nil {
		h.log.Error("failed to encode json", "error", err)
	}
}

func (h *handler) DeleteGroup(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	unparsedID := r.PathValue("id")

	id, err := uuid.Parse(unparsedID)
	if err != nil {
		h.handleError(w, errors.Join(ErrInvalidGroupID, err))
		return
	}

	err = h.svc.deleteGroup(r.Context(), id)
	if err != nil {
		h.handleError(w, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) UpdateGroup(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	unparsedID := r.PathValue("id")

	id, err := uuid.Parse(unparsedID)
	if err != nil {
		h.handleError(w, errors.Join(ErrInvalidGroupID, err))
		return
	}

	var req UpdateGroupRequest
	err = json.NewDecoder(r.Body).Decode(&req)
	if err != nil {
		h.handleError(w, errors.Join(ErrInvalidJSON, err))
		return
	}

	if req.Name == "" ||
		len(req.Name) > MaxUsernameLength {
		h.handleError(w, ErrInvalidRequest)
		return
	}

	group, err := h.svc.updateGroup(r.Context(), id, req)
	if err != nil {
		h.handleError(w, err)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	err = json.NewEncoder(w).Encode(group)
	if err != nil {
		h.log.Error("failed to encode json", "error", err)
	}
}
