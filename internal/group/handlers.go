// Package group placeholder
package group

import (
	"log/slog"
	"net/http"
)

type handler struct {
	service service
}

func NewHandler(s service) *handler {
	if s == nil {
		panic("i hate you")
	}

	return &handler{
		service: s,
	}
}

func (h *handler) CreateGroup(w http.ResponseWriter, r *http.Request) {
	slog.Debug("CreateGroup callback") // make middleware logger
}

func (h *handler) ListGroup(w http.ResponseWriter, r *http.Request) {
	slog.Debug("ListGroup callback")
}

func (h *handler) FindGroup(w http.ResponseWriter, r *http.Request) {
	slog.Debug("FindGroup callback")
}

func (h *handler) DeleteGroup(w http.ResponseWriter, r *http.Request) {
	slog.Debug("DeleteGroup callback")
}

func (h *handler) UpdateGroup(w http.ResponseWriter, r *http.Request) {
	slog.Debug("UpdateGroup callback")
}
