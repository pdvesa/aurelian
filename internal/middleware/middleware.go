// Package middleware basically wrappers for http handle
// logging etc usless, if expanded to rate limit etc use actual package :)()()()
package middleware

import (
	"net/http"
	"time"

	"aurelian/internal/logging"
)

func Log(log logging.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		next.ServeHTTP(w, r)

		log.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"duration", time.Since(start),
		)
	})
} // setup logger interface and instance in main and the main config there
// use defer
// if more middleware use chi
// i guess settign up config instance in main couples all users but as long as these are internal no need to make interface per package
// actually need to decouple if we want other pointers than slog
