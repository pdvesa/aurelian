package contact

import (
	"encoding/json"
	"errors"
	"net/http"
)

var (
	ErrContactNotFound  = errors.New("contact not found")
	ErrContactNotUnique = errors.New("contact already exists")
	ErrInvalidJSON      = errors.New("invalid json body")
	ErrInvalidRequest   = errors.New("invalid request parameter(s)")
	ErrInvalidContactID = errors.New("invalid contact_id")
	ErrDatabaseTimeout  = errors.New("database timeout")
	ErrRequestTimeout   = errors.New("request timeout")
)

type ErrorResponse struct {
	Status  int    `json:"status"`
	Message string `json:"message"`
}

func (h *handler) handleError(w http.ResponseWriter, err error) {
	var status int
	var message string
	switch {
	case errors.Is(err, ErrContactNotFound):
		status = http.StatusNotFound
		message = ErrContactNotFound.Error()

	case errors.Is(err, ErrContactNotUnique):
		status = http.StatusConflict
		message = ErrContactNotUnique.Error()

	case errors.Is(err, ErrInvalidJSON):
		status = http.StatusBadRequest
		message = ErrInvalidJSON.Error()

	case errors.Is(err, ErrInvalidRequest):
		status = http.StatusBadRequest
		message = ErrInvalidRequest.Error()

	case errors.Is(err, ErrInvalidContactID):
		status = http.StatusBadRequest
		message = ErrInvalidContactID.Error()

	case errors.Is(err, ErrDatabaseTimeout):
		status = http.StatusGatewayTimeout
		message = ErrDatabaseTimeout.Error()

	case errors.Is(err, ErrRequestTimeout):
		status = http.StatusRequestTimeout
		message = ErrRequestTimeout.Error()

	default:
		status = http.StatusInternalServerError
		message = http.StatusText(status)
	}

	if status == http.StatusNotFound || status == http.StatusBadRequest {
		h.log.Debug("contact request failed", "status", status, "err", err)
	} else {
		h.log.Error("contact request failed", "status", status, "err", err)
	}

	response := ErrorResponse{
		Status:  status,
		Message: message,
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// comical, i guess local copy is okaey
	err = json.NewEncoder(w).Encode(response)
	if err != nil {
		h.log.Error("failed to encode json", "err", err)
	}
}
