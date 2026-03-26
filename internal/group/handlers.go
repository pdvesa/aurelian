// Package group placeholder
package group

import (
	"aurelian/internal/logging"
	"encoding/json"
	"net/http"
)

type handler struct {
	service service
	logger  logging.Logger
}

func NewHandler(s service, l logging.Logger) *handler {
	if s == nil {
		panic("i hate you")
	} // could use default logger if nil

	return &handler{
		service: s,
		logger:  l,
	}
}

func (h *handler) CreateGroup(w http.ResponseWriter, r *http.Request) {
}

//func (h *handler) ListGroup(w http.ResponseWriter, r *http.Request) {
//}

func (h *handler) FindGroup(w http.ResponseWriter, r *http.Request) {
}

func (h *handler) DeleteGroup(w http.ResponseWriter, r *http.Request) {
}

func (h *handler) UpdateGroup(w http.ResponseWriter, r *http.Request) {
}

func (h *handler) ListGroup(w http.ResponseWriter, r *http.Request) {
	groups, err := h.service.listGroup(r.Context())
	if err != nil {
		h.logger.Error("failed to list group", "error", err)
		http.Error(w, "failed to list groups", http.StatusInternalServerError)
		return
	} // diffirent errors here from service

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	// omnissiah be praised
	err = json.NewEncoder(w).Encode(groups)
	if err != nil {
		h.logger.Error("failed to encode json", "error", err)
	} // we could buffer before sending but i pray the omnissiah that encoding doesnt fail
}
