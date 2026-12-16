package middleware

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

/* HELPERS */

// newTestLogger returns a logger that writes into a buffer instead of the terminal
func newTestLogger() (*slog.Logger, *bytes.Buffer) {
	buf := new(bytes.Buffer)
	handler := slog.NewTextHandler(buf, nil)
	logger := slog.New(handler)
	return logger, buf
}

// assertLogged fails the test if any of the wanted pieces of text is missing
func assertLogged(t *testing.T, buf *bytes.Buffer, wants ...string) {
	t.Helper()

	got := buf.String()
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("log %q does not contain %q", got, want)
		}
	}
}

// assertNothingLogged fails the test if anything at all was logged
func assertNothingLogged(t *testing.T, buf *bytes.Buffer) {
	t.Helper()

	if buf.Len() != 0 {
		t.Errorf("expected no log, got %q", buf.String())
	}
}

/* TESTS */

/* LOG */

func TestLog(t *testing.T) {
	t.Run("logs method, path and duration", func(t *testing.T) {
		// synctest gives the test a fake clock: the 2 second sleep below
		// finishes instantly, and the logged duration is exactly 2s.
		synctest.Test(t, func(t *testing.T) {
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				time.Sleep(2 * time.Second)
			})
			logger, buf := newTestLogger()
			handler := Log(next, logger)

			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/users", nil)
			handler.ServeHTTP(rec, req)

			assertLogged(t, buf,
				"level=INFO",
				"msg=request",
				"method=POST",
				"path=/users",
				"duration=2s",
			)
		})
	})

	t.Run("passes the response from next through", func(t *testing.T) {
		called := false
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			called = true
			w.WriteHeader(http.StatusCreated)
		})
		logger, _ := newTestLogger()
		handler := Log(next, logger)

		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/users", nil)
		handler.ServeHTTP(rec, req)

		if !called {
			t.Error("next handler was not called")
		}
		if rec.Code != http.StatusCreated {
			t.Errorf("status = %d, want %d", rec.Code, http.StatusCreated)
		}
	})
}

/* DEADLINE */

func TestDeadline(t *testing.T) {
	const d = time.Minute

	t.Run("gives the handler a deadline d from now", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var deadline time.Time
			var hasDeadline bool
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				deadline, hasDeadline = r.Context().Deadline()
			})
			logger, buf := newTestLogger()
			handler := Deadline(next, d, logger)

			start := time.Now()
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			handler.ServeHTTP(rec, req)

			if !hasDeadline {
				t.Fatal("handler's context has no deadline")
			}
			want := start.Add(d)
			if !deadline.Equal(want) {
				t.Errorf("deadline = %v, want %v", deadline, want)
			}
			assertNothingLogged(t, buf)
		})
	})

	t.Run("cancels the context and logs when the deadline passes", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var ctxErr error
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				<-r.Context().Done()
				ctxErr = r.Context().Err()
			})
			logger, buf := newTestLogger()
			handler := Deadline(next, d, logger)

			start := time.Now()
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/users", nil)
			handler.ServeHTTP(rec, req)

			if !errors.Is(ctxErr, context.DeadlineExceeded) {
				t.Errorf("context error = %v, want DeadlineExceeded", ctxErr)
			}
			elapsed := time.Since(start)
			if elapsed != d {
				t.Errorf("handler was released after %v, want %v", elapsed, d)
			}
			assertLogged(t, buf,
				"level=WARN",
				`msg="request hit its deadline"`,
				"method=POST",
				"path=/users",
				"limit=1m0s",
			)
		})
	})

	t.Run("keeps a cancelled parent cancelled and does not log it", func(t *testing.T) {
		// A cancelled parent is what a client disconnect looks like.
		// It must reach the handler, and must not be logged as a timeout.
		parent, cancel := context.WithCancel(context.Background())
		cancel()

		var ctxErr error
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctxErr = r.Context().Err()
		})
		logger, buf := newTestLogger()
		handler := Deadline(next, d, logger)

		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(parent, http.MethodGet, "/", nil)
		handler.ServeHTTP(rec, req)

		if !errors.Is(ctxErr, context.Canceled) {
			t.Errorf("context error = %v, want Canceled", ctxErr)
		}
		assertNothingLogged(t, buf)
	})
}

/* CROSS ORIGIN */

type originCase struct {
	name         string
	method       string
	secFetchSite string
	origin       string
}

// newOriginRequest builds a request to "/" from an originCase.
// Requests made with httptest always have the Host "example.com".
func newOriginRequest(tc originCase) *http.Request {
	req := httptest.NewRequest(tc.method, "/", nil)
	if tc.secFetchSite != "" {
		req.Header.Set("Sec-Fetch-Site", tc.secFetchSite)
	}
	if tc.origin != "" {
		req.Header.Set("Origin", tc.origin)
	}
	return req
}

func TestSameOrigin(t *testing.T) {
	// Requests that must reach the next handler.
	allowed := []originCase{
		{
			name:         "same-origin POST",
			method:       http.MethodPost,
			secFetchSite: "same-origin",
			origin:       "https://example.com",
		},
		{
			name:         "POST the user started directly, e.g. from a bookmark",
			method:       http.MethodPost,
			secFetchSite: "none",
		},
		{
			name:   "POST without browser headers, e.g. curl",
			method: http.MethodPost,
		},
		{
			name:   "POST from an old browser whose Origin matches the Host",
			method: http.MethodPost,
			origin: "https://example.com",
		},
		{
			name:         "cross-site GET",
			method:       http.MethodGet,
			secFetchSite: "cross-site",
			origin:       "https://evil.example",
		},
		{
			name:         "cross-site HEAD",
			method:       http.MethodHead,
			secFetchSite: "cross-site",
			origin:       "https://evil.example",
		},
		{
			name:         "cross-site OPTIONS",
			method:       http.MethodOptions,
			secFetchSite: "cross-site",
			origin:       "https://evil.example",
		},
	}

	for _, tc := range allowed {
		t.Run("allows "+tc.name, func(t *testing.T) {
			called := false
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
			})
			logger, buf := newTestLogger()
			handler := SameOrigin(next, logger)

			rec := httptest.NewRecorder()
			req := newOriginRequest(tc)
			handler.ServeHTTP(rec, req)

			if !called {
				t.Error("next handler was not called")
			}
			if rec.Code != http.StatusOK {
				t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
			}
			assertNothingLogged(t, buf)
		})
	}

	// Requests that must be stopped with a 403.
	rejected := []originCase{
		{
			name:         "cross-site POST",
			method:       http.MethodPost,
			secFetchSite: "cross-site",
			origin:       "https://evil.example",
		},
		{
			name:         "POST from another subdomain (same-site is not same-origin)",
			method:       http.MethodPost,
			secFetchSite: "same-site",
			origin:       "https://app.example.com",
		},
		{
			name:         "cross-site PUT",
			method:       http.MethodPut,
			secFetchSite: "cross-site",
			origin:       "https://evil.example",
		},
		{
			name:         "cross-site DELETE",
			method:       http.MethodDelete,
			secFetchSite: "cross-site",
			origin:       "https://evil.example",
		},
		{
			name:   "POST from an old browser whose Origin does not match the Host",
			method: http.MethodPost,
			origin: "https://evil.example",
		},
	}

	for _, tc := range rejected {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			called := false
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
			})
			logger, buf := newTestLogger()
			handler := SameOrigin(next, logger)

			rec := httptest.NewRecorder()
			req := newOriginRequest(tc)
			handler.ServeHTTP(rec, req)

			// This is the check that catches a missing "return".
			if called {
				t.Error("next handler was called for a rejected request")
			}
			if rec.Code != http.StatusForbidden {
				t.Errorf("status = %d, want %d", rec.Code, http.StatusForbidden)
			}

			contentType := rec.Header().Get("Content-Type")
			if contentType != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", contentType)
			}

			var body errorResponse
			err := json.NewDecoder(rec.Body).Decode(&body)
			if err != nil {
				t.Fatalf("response body is not valid JSON: %v", err)
			}
			want := errorResponse{
				Status:  http.StatusForbidden,
				Message: "cross-origin request rejected",
			}
			if body != want {
				t.Errorf("body = %+v, want %+v", body, want)
			}

			assertLogged(t, buf,
				"level=INFO",
				`msg="cross-origin request rejected"`,
				"method="+tc.method,
				"path=/",
				"origin="+tc.origin,
				"reason=",
			)
		})
	}
}
