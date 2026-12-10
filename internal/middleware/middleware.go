// Package middleware provides HTTP middleware for the API server.
package middleware

import (
	"aurelian/internal/logging"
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
