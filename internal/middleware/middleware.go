// Package middleware basically wrappers for http handle
// logging etc usless, if expanded to rate limit etc use actual package :)()()()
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

		log.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"duration", time.Since(start),
		)
	})
}

// if more middleware use chi or some
// catch http status
