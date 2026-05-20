// Package sms handles sending esemes
package sms

import (
	"aurelian/internal/logging"
	"encoding/json"
	"errors"
	"net/http"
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

// i changed my mind and allowed arrays of contacts and/or groups
func (h *handler) SendSMS(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	// make program generate token for master user at startup, or something
	// make middleware to check user token

	var req sendSMSRequest
	err := json.NewDecoder(r.Body).Decode(&req)
	if err != nil {
		h.handleError(w, errors.Join(ErrInvalidJSON, err))
		return
	}

	// maybe validate some inputs here man

	err = h.svc.sendSMS(r.Context(), req)
	if err != nil {
		h.handleError(w, err)
		return
	}

	// REMEMBER: make responses consistent (json etc, no mixed text and json)
	w.WriteHeader(http.StatusAccepted)
}
