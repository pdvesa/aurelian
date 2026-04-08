package group

import (
	"encoding/json"
	"errors"
	"net/http"
)

// could use map to map them and get rid of switch as im starting to dislike this
// wont be really descriptive for some api errors etc.
// still better than just status to text

// could also just use struct and match error interface
// middleware error logger and returning error from handler still option
// could also make ErrGroup... etc. functions to make error returns more pleasant to read
// i think the error struct with status code/details/whatever set in service and/or handler would be easier to maintain than ghazillion diffirent domain errors

var (
	ErrGroupNotFound    = errors.New("group not found")
	ErrGroupNotUnique   = errors.New("group already exists")
	ErrNonExisting      = errors.New("resource does not exist") // for join tables, should differ which key is failing
	ErrInvalidJSON      = errors.New("invalid json body")
	ErrInvalidRequest   = errors.New("invalid request parameter(s)")
	ErrInvalidGroupID   = errors.New("invalid group_id")
	ErrInvalidContactID = errors.New("invalid contact_id")
	ErrDatabaseTimeout  = errors.New("database timeout")
	ErrRequestTimeout   = errors.New("request timeout")
)

// if handlers changed to return errors simply modify this func instead of every handler
// writer would be useless though
// not supporting extra details for now (not going to face public anyways)
// i dont know if handler should own this, i guess its okay, nobody else SHOULD NOT use it anyway
func (h *handler) handleError(w http.ResponseWriter, err error) {
	var status int
	var message string
	switch {
	case errors.Is(err, ErrGroupNotFound):
		status = http.StatusNotFound
		message = ErrGroupNotFound.Error()

	case errors.Is(err, ErrGroupNotUnique):
		status = http.StatusConflict
		message = ErrGroupNotUnique.Error()

	case errors.Is(err, ErrNonExisting):
		status = http.StatusNotFound
		message = ErrNonExisting.Error()

	case errors.Is(err, ErrInvalidJSON):
		status = http.StatusBadRequest
		message = ErrInvalidJSON.Error()

	case errors.Is(err, ErrInvalidRequest):
		status = http.StatusBadRequest
		message = ErrInvalidRequest.Error()

	case errors.Is(err, ErrInvalidGroupID):
		status = http.StatusBadRequest
		message = ErrInvalidGroupID.Error()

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
		h.log.Debug("group request failed", "status", status, "err", err)
	} else {
		h.log.Error("group request failed", "status", status, "err", err)
	}

	response := map[string]any{
		"status":  status,
		"message": message,
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	err = json.NewEncoder(w).Encode(response)
	if err != nil {
		h.log.Error("failed to encode json", "err", err)
	}
}
