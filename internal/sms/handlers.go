// Package sms handles sending esemes
package sms

import (
	"aurelian/internal/logging"
	"encoding/json"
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

// maybe change db schema to message have less and everything else into recipient
// i modified on go to allow arrays of contacts/groups
func (h *handler) SendSMS(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	// make program generate token for master user at startup, or something
	// make middleware to check user token

	var req sendSMSRequest
	err := json.NewDecoder(r.Body).Decode(&req)
	if err != nil {
		// h.handleError(w, errors.Join(ErrInvalidJSON, err))
		h.log.Debug("placeholder", "err", err)
		return
	}

	err = h.svc.sendSMS(r.Context(), req)
	if err != nil {
		// h.handleError(w, err)
		h.log.Debug("placeholder", "err", err)
		return
	}

	h.log.Debug("output", "req", req)

	w.WriteHeader(http.StatusNoContent)
}
