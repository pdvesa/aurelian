package middleware

import (
	"aurelian/internal/group"
	"aurelian/internal/logging"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

type apiError struct {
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
	} /*else if errors.As(err, &contactErr) {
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
	}*/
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
				log.Error("failed to encode json", "error", err)
			}
		}
	})
}

func Log(next http.Handler, log logging.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		next.ServeHTTP(w, r)

		log.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"duration", time.Since(start),
		)
	})
}

// errors could be logged in logger but sending responses should not
/*func Error(next func(w http.ResponseWriter, req *http.Request) error, log logging.Logger) http.HandlerFunc {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := next(w, r)
		if err != nil {
			// preset
			status := http.StatusInternalServerError
			// message := "server combusted"

			//apiError, ok := err.(*ApiError)
			//if ok {
			//	status = apiError.Status
			//	// message = apiError.message
			//}

			var groupErr *group.GroupError
			if errors.As(err, &groupErr) {
				status = groupErr.Status
				log.Error("failed request", "err", groupErr.Message)
			} else {
				// Unknown error - log it
				log.Error("unknown error", "err", err.Error())
			}

			// this is kinda wip, i dont support detailed error messages to client yet
			response := map[string]any{
				"status":  status,
				"message": http.StatusText(status),
			}

			// ids etc would make this logging more useful also
			//if apiError.Message != "" {
			//	log.Error("failed request", "err", apiError.Message)
			//

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			err := json.NewEncoder(w).Encode(response)
			if err != nil {
				log.Error("failed to encode json", "error", err)
			}
		} else {
			// backup
			log.Warn("middleware error logger backup branch")
			http.Error(w, "server combusted", http.StatusInternalServerError)
		}
	})
}*/

// if more middleware use chi or some
// catch http status
