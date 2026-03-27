// Package group placeholder
package group

import (
	"aurelian/internal/logging"
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
)

type handler struct {
	service service
	logger  logging.Logger
}

func NewHandler(s service, l logging.Logger) *handler {
	if s == nil || l == nil {
		panic("i hate you")
	} // could use default logger if nil

	return &handler{
		service: s,
		logger:  l,
	}
}

func (h *handler) CreateGroup(w http.ResponseWriter, r *http.Request) {
	if r.Body == nil {
		h.logger.Error("PLEASE NO EMPTY BODIES")
		http.Error(w, "PLEASE NO EMPTY BODIES", http.StatusBadRequest)
		return
	}

	defer r.Body.Close()

	var req CreateGroupRequest
	err := json.NewDecoder(r.Body).Decode(&req)
	if err != nil {
		h.logger.Error("failed to decode request body", "err", err)
		// could be bad request etc. .......
		http.Error(w, "failed to decode request body", http.StatusInternalServerError)
		return
	}
	// validate here or service?
	group, err := h.service.createGroup(r.Context(), req)
	if err != nil {
		// gazillion diffirent reasons
		h.logger.Error("failed to create a group", "error", err)
		http.Error(w, "failed to create a group", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)

	// it is not properly jsoned, i dont know if i need separate db struct. YOU GET A STRUCT, YOU GET A...
	err = json.NewEncoder(w).Encode(group.ID) // just return id
	if err != nil {
		h.logger.Error("failed to encode json", "error", err)
	}
}

func (h *handler) ListGroup(w http.ResponseWriter, r *http.Request) {
	groups, err := h.service.listGroup(r.Context())
	// TODO differentiate errors
	if err != nil {
		h.logger.Error("failed to list groups", "error", err)
		http.Error(w, "failed to list groups", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	// omnissiah be praised
	err = json.NewEncoder(w).Encode(groups)
	if err != nil {
		h.logger.Error("failed to encode json", "error", err)
	} // we could buffer before sending but i pray the omnissiah that encoding doesnt fail
}

func (h *handler) FindGroup(w http.ResponseWriter, r *http.Request) {
	unparsedID := r.PathValue("id")
	if unparsedID == "" {
		h.logger.Error("no group_id")
		http.Error(w, "no group_id", http.StatusBadRequest)
		return
	}

	id, err := uuid.Parse(unparsedID)
	if err != nil {
		h.logger.Error("invalid group_id", "err", err)
		http.Error(w, "invalid group_id", http.StatusBadRequest)
		return
	}

	group, err := h.service.findGroup(r.Context(), id)
	// at least 404 and 500
	if err != nil {
		h.logger.Error("failed to find group", "id", id, "error", err)
		http.Error(w, "failed to find group", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	err = json.NewEncoder(w).Encode(group)
	if err != nil {
		h.logger.Error("failed to encode json", "error", err)
	}
}

func (h *handler) DeleteGroup(w http.ResponseWriter, r *http.Request) {
	unparsedID := r.PathValue("id")
	if unparsedID == "" {
		h.logger.Error("no group_id")
		http.Error(w, "no group_id", http.StatusBadRequest)
		return
	}

	id, err := uuid.Parse(unparsedID)
	if err != nil {
		h.logger.Error("invalid group_id", "err", err)
		http.Error(w, "invalid group_id", http.StatusBadRequest)
		return
	}

	err = h.service.deleteGroup(r.Context(), id)
	if err != nil {
		h.logger.Error("failed to delete group", "id", id, "err", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) UpdateGroup(w http.ResponseWriter, r *http.Request) {
	if r.Body == nil {
		h.logger.Error("PLEASE NO EMPTY BODIES")
		http.Error(w, "PLEASE NO EMPTY BODIES", http.StatusBadRequest)
		return
	}

	defer r.Body.Close()

	unparsedID := r.PathValue("id")
	if unparsedID == "" {
		h.logger.Error("no group_id")
		http.Error(w, "no group_id", http.StatusBadRequest)
		return
	}

	id, err := uuid.Parse(unparsedID)
	if err != nil {
		h.logger.Error("invalid group_id", "err", err)
		http.Error(w, "invalid group_id", http.StatusBadRequest)
		return
	}

	var req UpdateGroupRequest
	err = json.NewDecoder(r.Body).Decode(&req)
	if err != nil {
		h.logger.Error("failed to decode request body", "err", err)
		// could be bad request etc. .......
		http.Error(w, "failed to decode request body", http.StatusInternalServerError)
		return
	}

	group, err := h.service.updateGroup(r.Context(), id, req)
	if err != nil {
		// gazillion diffirent reasons
		h.logger.Error("failed to update the group", "id", id, "error", err)
		http.Error(w, "failed to update the group", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	err = json.NewEncoder(w).Encode(group) // it is not properly jsoned, i dont know if i need separate db struct. YOU GET A STRUCT, YOU GET A...
	if err != nil {
		h.logger.Error("failed to encode json", "error", err)
	}
}
