// Package json helper for marshaling unmarshaling writing etc USELESS ABS BASICALLY
package json

import (
	"aurelian/internal/logging"
	"encoding/json"
	"net/http"
)

type JSONResponse struct {
	body   string // there might be way even without package to have it already be in more refined form (could make helper at least)
	status int
} // name is stupid and i dont even know if needs to reside here

func WriteJSONResponse(w http.ResponseWriter, status int, data any, log logging.Logger) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	err := json.NewEncoder(w).Encode(data)
	if err != nil {
		log.Error("json encoding", "error", err)
	}
}

// i dont know if i wil leven need this ever
