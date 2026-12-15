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

func TestLogOutput(t *testing.T) {
	const anyText = "<any non-empty text>" // reason comes from the standard library, so its text isn't pinned
	waitForDeadline := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	})
	rejected := httptest.NewRequest("POST", "http://localhost/groups", nil)
	rejected.Header.Set("Origin", "https://evil.example")
	rejected.Header.Set("Sec-Fetch-Site", "cross-site")

	tests := []struct {
		name  string
		build func(*slog.Logger) http.Handler
		req   *http.Request
		want  map[string]any
	}{
		{
			"cross-origin request rejected",
			func(l *slog.Logger) http.Handler { return SameOrigin(http.NotFoundHandler(), l) },
			rejected,
			map[string]any{
				"level": "INFO", "msg": "cross-origin request rejected", "method": "POST", "path": "/groups",
				"origin": "https://evil.example", "sec_fetch_site": "cross-site", "reason": anyText,
			},
		},
		{
			"request hit its deadline",
			func(l *slog.Logger) http.Handler { return Deadline(waitForDeadline, time.Millisecond, l) },
			httptest.NewRequest("GET", "/groups", nil),
			map[string]any{
				"level": "WARN", "msg": "request hit its deadline", "method": "GET", "path": "/groups",
				"limit": float64(time.Millisecond), // durations are nanoseconds in JSON
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			tt.build(slog.New(slog.NewJSONHandler(&buf, nil))).ServeHTTP(httptest.NewRecorder(), tt.req)

			var got map[string]any
			if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
				t.Fatalf("log is not one JSON line: %v: %q", err, buf.String())
			}
			delete(got, "time")
			for k, want := range tt.want {
				switch have := got[k]; {
				case want == anyText:
					if s, ok := have.(string); !ok || s == "" {
						t.Errorf("%s = %v, want a non-empty string", k, have)
					}
				case have != want:
					t.Errorf("%s = %v, want %v", k, have, want)
				}
				delete(got, k)
			}
			if len(got) != 0 {
				t.Errorf("unexpected log fields: %v", got)
			}
		})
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
		next := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
				err = context.Cause(r.Context())
			case <-time.After(5 * time.Second):
			}
		})
		h := Deadline(next, time.Millisecond, slog.New(slog.DiscardHandler))
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))

		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("cause = %v, want DeadlineExceeded", err)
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
