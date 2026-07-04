// Package middleware provides HTTP middleware for the API server.
package middleware

import (
	//"aurelian/internal/group"
	"aurelian/internal/logging"
	//"encoding/json"
	//"errors"
	"net/http"
	"time"
)

func Log(next http.Handler, log logging.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		next.ServeHTTP(w, r)

		// hardcoded to lessen healthcheck noise
		if r.URL.Path != "/status" {
			log.Info("request",
				"method", r.Method,
				"path", r.URL.Path,
				"duration", time.Since(start),
			)
		}
	})
}

// timeout function?

// if more middleware use chi or some
// catch http status

/*type apiError struct {
	status  int
	details string
}

func convertError(err error, log logging.Logger) apiError {
	var groupErr *group.GroupError
	// var contactErr *contact.ContactError
	if errors.As(err, &groupErr) {
		log.Error("failed request", "err", groupErr.Err, "status", groupErr.Status, "details", groupErr.Details)
		var details string
		if groupErr.Details != "" {
			details = groupErr.Details
		} else {
			details = http.StatusText(groupErr.Status)
		}
		return apiError{
			status:  groupErr.Status,
			details: details,
		}
	} else if errors.As(err, &contactErr) {
		log.Error("failed request", "err", contactErr.Err, "status", contactErr.Status, "details", contactErr.Details)
		var details string
		if contactErr.Details != "" {
			details = contactErr.Details
		} else {
			details = http.StatusText(contactErr.Status)
		}
		return apiError{
			status:  contactErr.Status,
			details: details,
		}
	}
	log.Error("unknown error", "err", err.Error())
	return apiError{
		status:  http.StatusInternalServerError,
		details: http.StatusText(http.StatusInternalServerError),
	}
}

// errors could be logged in logger but sending responses should not
func Error(next func(w http.ResponseWriter, req *http.Request) error, log logging.Logger) http.HandlerFunc {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := next(w, r)
		// should err == nil even be considered?
		if err != nil {
			apiErr := convertError(err, log)

			response := map[string]any{
				"status":  apiErr.status,
				"message": apiErr.details,
			}

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(apiErr.status)
			err := json.NewEncoder(w).Encode(response)
			if err != nil {
				log.Error("failed to encode json", "err", err)
			}
		}
	})
}*/
