package main

import (
	"aurelian/config"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

const guard = 5 * time.Second

// wait returns the next value from ch, or fails the test after guard.
func wait[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(guard):
		t.Fatalf("timed out waiting for %s", what)
		panic("unreachable")
	}
}

// waitDial polls until dialing addr succeeds (up) or fails (!up).
func waitDial(t *testing.T, addr string, up bool) {
	t.Helper()
	deadline := time.Now().Add(guard)
	for {
		c, err := net.DialTimeout("tcp", addr, guard)
		if err == nil {
			_ = c.Close()
		}
		if (err == nil) == up {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("dial %s: up=%v not reached in time (err=%v)", addr, up, err)
		}
		runtime.Gosched()
	}
}

type result struct {
	status int
	body   string
	err    error
}

// get starts a GET in the background and delivers its outcome on the returned channel.
func get(addr, path string) <-chan result {
	ch := make(chan result, 1)
	go func() {
		client := &http.Client{Timeout: 2 * guard, Transport: &http.Transport{DisableKeepAlives: true}}
		resp, err := client.Get("http://" + addr + path)
		if err != nil {
			ch <- result{err: err}
			return
		}
		defer func() { _ = resp.Body.Close() }()
		b, err := io.ReadAll(resp.Body)
		ch <- result{status: resp.StatusCode, body: string(b), err: err}
	}()
	return ch
}

func listen(t *testing.T) (net.Listener, int) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("listener addr is %T, want *net.TCPAddr", ln.Addr())
	}
	return ln, tcpAddr.Port
}

// freePort returns a port that was free a moment ago.
func freePort(t *testing.T) int {
	t.Helper()
	ln, port := listen(t)
	_ = ln.Close()
	return port
}

func newTestAPI(port int, shutdownTimeout time.Duration) *api {
	return &api{
		config:          config.Config{HTTP: config.HTTPConfig{Address: "127.0.0.1", Port: port, Timeout: guard}},
		logger:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		shutdownTimeout: shutdownTimeout,
	}
}

// startTestRun runs the api in the background on a free port and waits until it accepts.
func startTestRun(t *testing.T, ctx context.Context, h http.Handler, shutdownTimeout time.Duration) (string, <-chan error) {
	t.Helper()
	port := freePort(t)
	done := make(chan error, 1)
	go func() { done <- newTestAPI(port, shutdownTimeout).run(ctx, h) }()
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	waitDial(t, addr, true)
	return addr, done
}

func TestRun_CleanShutdown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	addr, done := startTestRun(t, ctx, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}), guard)

	if r := wait(t, get(addr, "/"), "GET"); r.err != nil || r.status != http.StatusOK {
		t.Fatalf("GET before shutdown = %d, %v, want 200", r.status, r.err)
	}
	cancel()
	if err := wait(t, done, "run to return"); err != nil {
		t.Fatalf("run returned %v, want nil", err)
	}
	if r := wait(t, get(addr, "/"), "GET"); r.err == nil {
		t.Fatalf("GET after shutdown = %d, want connection error", r.status)
	}
}

func TestRun_InFlightRequestCompletes(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	release := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/slow" {
			return
		}
		close(started)
		<-release
		if _, err := w.Write([]byte("done")); err != nil {
			return
		}
	})
	addr, done := startTestRun(t, ctx, h, guard)

	res := get(addr, "/slow")
	wait(t, started, "the handler to start")
	cancel()
	waitDial(t, addr, false) // the listener is closed, the request is still running

	select {
	case err := <-done:
		t.Fatalf("run returned (%v) while a request was still in flight", err)
	case <-time.After(50 * time.Millisecond):
	}

	close(release)
	if r := wait(t, res, "the in-flight response"); r.err != nil || r.status != http.StatusOK || r.body != "done" {
		t.Fatalf("got %d %q, %v, want 200 \"done\"", r.status, r.body, r.err)
	}
	if err := wait(t, done, "run to return"); err != nil {
		t.Fatalf("run returned %v, want nil", err)
	}
}

func TestRun_ShutdownTimeoutForcesClose(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	ctxDone := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/slow" {
			return
		}
		close(started)
		select {
		case <-r.Context().Done():
			close(ctxDone)
		case <-time.After(2 * guard): // only reached if run never closes the connection
		}
	})
	addr, done := startTestRun(t, ctx, h, 50*time.Millisecond)

	res := get(addr, "/slow")
	wait(t, started, "the handler to start")
	cancel()

	err := wait(t, done, "run to return")
	if err == nil || !strings.Contains(err.Error(), "server shutdown:") {
		t.Fatalf("error = %v, want it to contain \"server shutdown:\"", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want it to wrap context.DeadlineExceeded", err)
	}
	wait(t, ctxDone, "the handler context to be cancelled")
	wait(t, res, "the client request to end")
}

func TestRun_AlreadyCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := newTestAPI(freePort(t), guard).run(ctx, http.NotFoundHandler()); err != nil {
		t.Fatalf("run returned %v, want nil", err)
	}
}

func TestRun_PortInUse(t *testing.T) {
	ln, port := listen(t)
	defer func() { _ = ln.Close() }()

	err := newTestAPI(port, guard).run(context.Background(), http.NotFoundHandler())
	if err == nil || !strings.Contains(err.Error(), "listen:") {
		t.Fatalf("error = %v, want it to contain \"listen:\"", err)
	}
	if errors.Is(err, http.ErrServerClosed) {
		t.Fatalf("error wraps http.ErrServerClosed: %v", err)
	}
}

func TestNewServer(t *testing.T) {
	a := &api{
		config: config.Config{HTTP: config.HTTPConfig{Address: "127.0.0.1", Port: 0, Timeout: 7 * time.Second}},
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	srv := a.newServer(http.NotFoundHandler())

	checks := []struct {
		name      string
		got, want any
	}{
		{"Addr", srv.Addr, "127.0.0.1:0"},
		{"Addr IPv6", (&api{config: config.Config{HTTP: config.HTTPConfig{Address: "::1", Port: 8080}}}).newServer(nil).Addr, "[::1]:8080"},
		{"ReadHeaderTimeout", srv.ReadHeaderTimeout, 5 * time.Second},
		{"ReadTimeout", srv.ReadTimeout, 7 * time.Second},
		{"WriteTimeout", srv.WriteTimeout, 7 * time.Second},
		{"IdleTimeout", srv.IdleTimeout, 120 * time.Second},
		{"MaxHeaderBytes", srv.MaxHeaderBytes, 16 << 10},
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			if c.got != c.want {
				t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
			}
		})
	}
	if srv.Handler == nil {
		t.Error("Handler is nil")
	}
}
