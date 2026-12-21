// Package middleware provides HTTP middleware for the API server.
package middleware

import (
	"aurelian/internal/logging"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
)

// statusRecorder remembers the response status for the request log line (D22).
type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (r *statusRecorder) WriteHeader(code int) {
	if !r.wroteHeader {
		r.status = code
		r.wroteHeader = true
	}
	r.ResponseWriter.WriteHeader(code)
}

// Write marks the header as sent: net/http sends 200 on the first Write, so a later
// WriteHeader changes nothing for the client.
func (r *statusRecorder) Write(b []byte) (int, error) {
	r.wroteHeader = true
	return r.ResponseWriter.Write(b) //nolint:wrapcheck // pass-through: the inner writer's error is the caller's to see
}

// Unwrap lets http.ResponseController reach the inner writer.
func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

// Log writes one line per request with method, path, status, duration and a new request ID,
// which it also sends back as X-Request-ID (D22).
func Log(next http.Handler, log logging.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		id := uuid.NewString()
		w.Header().Set("X-Request-ID", id)
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

		next.ServeHTTP(rec, r)

		// hardcoded to lessen healthcheck noise
		if r.URL.Path != "/status" {
			log.Info("request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", rec.status,
				"duration", time.Since(start),
				"request_id", id,
			)
		}
	})
}

// Deadline gives every request a deadline of d. It cancels the request context, so database
// calls end; the handler still writes its own error response.
func Deadline(next http.Handler, d time.Duration, log logging.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), d)
		defer cancel()

		next.ServeHTTP(w, r.WithContext(ctx))

		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			// i know this gets called after the handler and not instantly when ctx fires
			log.Warn("request hit its deadline", "method", r.Method, "path", r.URL.Path, "limit", d)
		}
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
	const status = http.StatusForbidden
	const msg = "cross-origin request rejected"

	cop := http.NewCrossOriginProtection()

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := cop.Check(r); err != nil {
			log.Info(msg,
				"method", r.Method,
				"path", r.URL.Path,
				"origin", r.Header.Get("Origin"),
				"sec_fetch_site", r.Header.Get("Sec-Fetch-Site"),
				"reason", err,
			)

			response := errorResponse{
				Status:  status,
				Message: msg,
			}

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)

			if err = json.NewEncoder(w).Encode(response); err != nil {
				log.Error("failed to encode json", "err", err)
			}
			return // leave before its too late
		}
		next.ServeHTTP(w, r)
	})
}

// if more middleware use chi or some
// catch http status
