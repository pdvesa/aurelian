// Package sms handles sending SMS messages via an external gateway.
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
	}

	return &handler{
		svc: s,
		log: l,
	}
}

// SendSMS godoc
//
//	@Summary		Send an SMS
//	@Description	Queues and dispatches an SMS to one or more recipients (individual contacts and/or groups).
//	@Description	Recipients of type "contacts" and "groups" may be mixed in the same request.
//	@Description	The response is 202 Accepted immediately; sending happens asynchronously.
//	@Description	Each recipient's delivery status is written back to the database after the gateway responds.
//	@Tags			sms
//	@Accept			json
//	@Param			request	body	SendSMSRequest	true	"SMS payload"
//	@Success		202	"Accepted — message queued for delivery"
//	@Failure		400	{object}	ErrorResponse	"Invalid request body or unknown recipient type"
//	@Failure		404	{object}	ErrorResponse	"Sender not found"
//	@Failure		408	{object}	ErrorResponse	"Request timeout"
//	@Failure		500	{object}	ErrorResponse	"Internal server error"
//	@Router			/send_sms [post]
func (h *handler) SendSMS(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	var req SendSMSRequest
	err := json.NewDecoder(r.Body).Decode(&req)
	if err != nil {
		h.handleError(w, errors.Join(ErrInvalidJSON, err))
		return
	}

	// mandatory no input validation complaint here
	err = h.svc.sendSMS(r.Context(), req)
	if err != nil {
		h.handleError(w, err)
		return
	}

	w.WriteHeader(http.StatusAccepted)
}
