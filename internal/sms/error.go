package sms

import (
	"encoding/json"
	"errors"
	"net/http"
)

var (
	ErrInvalidJSON    = errors.New("invalid json body")
	ErrInvalidRequest = errors.New("invalid request parameter(s)")
	ErrSenderNotFound = errors.New("sender not found")
	ErrRequestTimeout = errors.New("request timeout")
)

// used only between repository and service (D01).
var (
	errNotFound     = errors.New("not found")
	errForeignKey   = errors.New("foreign key violation")
	errInvalidInput = errors.New("invalid input")
	errTooMany      = errors.New("too many recipients")
)

type ErrorResponse struct {
	Status  int    `json:"status"`
	Message string `json:"message"`
}

func (h *handler) handleError(w http.ResponseWriter, err error) {
	var status int
	var message string
	switch {
	case errors.Is(err, ErrInvalidJSON):
		status = http.StatusBadRequest
		message = ErrInvalidJSON.Error()

	case errors.Is(err, ErrInvalidRequest):
		status = http.StatusBadRequest
		message = ErrInvalidRequest.Error()

	case errors.Is(err, ErrSenderNotFound):
		status = http.StatusNotFound
		message = ErrSenderNotFound.Error()

	case errors.Is(err, ErrRequestTimeout):
		status = http.StatusRequestTimeout
		message = ErrRequestTimeout.Error()

	default:
		status = http.StatusInternalServerError
		message = http.StatusText(status)
	}

	if status == http.StatusBadRequest || status == http.StatusNotFound {
		h.log.Debug("sms request failed", "status", status, "err", err)
	} else {
		h.log.Error("sms request failed", "status", status, "err", err)
	}

	response := ErrorResponse{
		Status:  status,
		Message: message,
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	err = json.NewEncoder(w).Encode(response)
	if err != nil {
		h.log.Error("failed to encode json", "err", err)
	}
}
