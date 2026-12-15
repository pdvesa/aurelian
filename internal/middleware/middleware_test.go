package middleware

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSameOrigin(t *testing.T) {
	const body = `{"status":403,"message":"cross-origin request rejected"}`
	site := func(v string) map[string]string { return map[string]string{"Sec-Fetch-Site": v} }
	origin := func(v string) map[string]string { return map[string]string{"Origin": v} }

	tests := []struct {
		name       string
		method     string
		headers    map[string]string
		wantStatus int
	}{
		{"no browser headers", "POST", nil, 200},
		{"same origin", "POST", site("same-origin"), 200},
		{"other website", "POST", site("cross-site"), 403},
		{"other port on localhost", "POST", site("same-site"), 403},
		{"origin only, matching host", "POST", origin("http://localhost"), 200},
		{"origin only, other host", "POST", origin("https://evil.example"), 403},
		{"other website PUT", "PUT", site("cross-site"), 403},
		{"other website DELETE", "DELETE", site("cross-site"), 403},
		{"other website GET", "GET", site("cross-site"), 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			called := false
			next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true })
			h := SameOrigin(next, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)))

			req := httptest.NewRequest(tt.method, "http://localhost/groups", nil)
			for k, v := range tt.headers {
				req.Header.Set(k, v)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if tt.wantStatus == 200 {
				if !called {
					t.Error("next was not called")
				}
				return
			}
			if called {
				t.Error("next was called on a rejected request")
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
				t.Errorf("Content-Type = %q", ct)
			}
			if got := strings.TrimSpace(rec.Body.String()); got != body {
				t.Errorf("body = %s, want %s", got, body)
			}
		})
	}
}

func TestSameOriginLog(t *testing.T) {
	var buf bytes.Buffer
	h := SameOrigin(http.NotFoundHandler(), slog.New(slog.NewTextHandler(&buf, nil)))

	req := httptest.NewRequest("POST", "http://localhost/groups", nil)
	req.Header.Set("Origin", "https://evil.example")
	h.ServeHTTP(httptest.NewRecorder(), req)

	out := buf.String()
	for _, want := range []string{"method=POST", "path=/groups", "origin=https://evil.example"} {
		if !strings.Contains(out, want) {
			t.Errorf("log %q misses %q", out, want)
		}
	}
}

func TestDeadline(t *testing.T) {
	t.Run("deadline is d from now", func(t *testing.T) {
		const d = time.Minute
		var deadline time.Time
		var ok bool
		next := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			deadline, ok = r.Context().Deadline()
		})
		var buf bytes.Buffer
		before := time.Now()
		Deadline(next, d, slog.New(slog.NewTextHandler(&buf, nil))).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))

		if !ok {
			t.Fatal("context has no deadline")
		}
		after := time.Now()
		if deadline.Before(before.Add(d)) || deadline.After(after.Add(d)) {
			t.Errorf("deadline %v not within %v..%v", deadline, before.Add(d), after.Add(d))
		}
		if buf.Len() != 0 {
			t.Errorf("handler finished in time but log has %q", buf.String())
		}
	})

	t.Run("expired deadline releases the handler", func(t *testing.T) {
		var err error
		var buf bytes.Buffer
		next := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
				err = context.Cause(r.Context())
			case <-time.After(5 * time.Second):
			}
		})
		h := Deadline(next, time.Millisecond, slog.New(slog.NewTextHandler(&buf, nil)))
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/groups", nil))

		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("cause = %v, want DeadlineExceeded", err)
		}
		for _, want := range []string{"request hit its deadline", "path=/groups"} {
			if !strings.Contains(buf.String(), want) {
				t.Errorf("log %q misses %q", buf.String(), want)
			}
		}
	})

	t.Run("cancelled parent stays cancelled", func(t *testing.T) {
		parent, cancel := context.WithCancel(context.Background())
		cancel()
		var err error
		next := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { err = r.Context().Err() })
		req := httptest.NewRequest("GET", "/", nil).WithContext(parent)
		Deadline(next, time.Minute, slog.New(slog.DiscardHandler)).ServeHTTP(httptest.NewRecorder(), req)

		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want Canceled", err)
		}
	})
}
