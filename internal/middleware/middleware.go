// Package middleware provides HTTP middleware for the API server.
package middleware

import (
	"aurelian/internal/logging"
	"context"
	"encoding/json"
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

// Deadline gives every request a deadline of d. It cancels the request context, so database
// calls end; the handler still writes its own error response.
func Deadline(next http.Handler, d time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), d)
		defer cancel()

		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

type errorResponse struct {
	Status  int    `json:"status"`
	Message string `json:"message"`
}

// SameOrigin rejects cross-origin browser writes with 403. It only concerns browsers:
// requests without Sec-Fetch-Site and Origin headers (curl, servers) pass, and
// GET/HEAD/OPTIONS always pass.
func SameOrigin(next http.Handler, log logging.Logger) http.Handler {
	const msg = "cross-origin request rejected"

	cop := http.NewCrossOriginProtection()
	cop.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.Info(msg, "method", r.Method, "path", r.URL.Path)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		err := json.NewEncoder(w).Encode(errorResponse{Status: http.StatusForbidden, Message: msg})
		if err != nil {
			log.Error("write response", "error", err)
		}
	}))

	return cop.Handler(next)
}

// if more middleware use chi or some
// catch http status
