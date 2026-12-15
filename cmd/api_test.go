package main

import (
	"aurelian/config"
	"aurelian/internal/logging"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const guard = 5 * time.Second

const testShutdownTimeout = 5 * time.Second

// chanLogger closes shutdownLogged when "shutting down" is logged.
type chanLogger struct {
	once           sync.Once
	shutdownLogged chan struct{}
	discard        *slog.Logger
}

func newChanLogger() *chanLogger {
	return &chanLogger{
		shutdownLogged: make(chan struct{}),
		discard:        slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func (l *chanLogger) Info(msg string, args ...any) {
	if msg == "shutting down" {
		l.once.Do(func() { close(l.shutdownLogged) })
	}
}
func (l *chanLogger) Warn(msg string, args ...any)  { l.discard.Warn(msg, args...) }
func (l *chanLogger) Error(msg string, args ...any) { l.discard.Error(msg, args...) }
func (l *chanLogger) Debug(msg string, args ...any) { l.discard.Debug(msg, args...) }

func newTestClient() *http.Client {
	return &http.Client{
		Timeout:   guard,
		Transport: &http.Transport{DisableKeepAlives: true},
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() { _ = ln.Close() }()
	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("listener addr is %T, want *net.TCPAddr", ln.Addr())
	}
	return tcpAddr.Port
}

func newTestAPI(port int, shutdownTimeout time.Duration, log logging.Logger) *api {
	return &api{
		config:          config.Config{HTTP: config.HTTPConfig{Address: "127.0.0.1", Port: port, Timeout: guard}},
		logger:          log,
		shutdownTimeout: shutdownTimeout,
	}
}

func startRun(ctx context.Context, a *api, h http.Handler) <-chan error {
	done := make(chan error, 1)
	go func() { done <- a.run(ctx, h) }()
	return done
}

// waitListening dials until the server accepts, since run binds the port in a goroutine.
func waitListening(t *testing.T, addr string) {
	t.Helper()
	deadline := time.Now().Add(guard)
	for {
		c, err := net.DialTimeout("tcp", addr, guard)
		if err == nil {
			_ = c.Close()
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not start listening: %v", err)
		}
		runtime.Gosched()
	}
}

func waitResult(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(guard):
		t.Fatal("run did not return in time")
		return nil
	}
}

// startTestRun starts run on a free port and waits until it accepts connections.
func startTestRun(t *testing.T, ctx context.Context, h http.Handler, shutdownTimeout time.Duration, log logging.Logger) (addr string, done <-chan error) {
	t.Helper()
	port := freePort(t)
	addr = net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	done = startRun(ctx, newTestAPI(port, shutdownTimeout, log), h)
	waitListening(t, addr)
	return addr, done
}

func TestRun_CleanShutdown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	addr, done := startTestRun(t, ctx, h, testShutdownTimeout, newChanLogger())
	client := newTestClient()

	resp, err := client.Get("http://" + addr + "/")
	if err != nil {
		t.Fatalf("GET before shutdown: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	cancel()
	if err := waitResult(t, done); err != nil {
		t.Fatalf("run returned %v, want nil", err)
	}

	resp, err = client.Get("http://" + addr + "/")
	if err == nil {
		_ = resp.Body.Close()
		t.Fatal("GET after shutdown succeeded, want connection error")
	}
}

func TestRun_InFlightRequestCompletes(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	started := make(chan struct{})
	release := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			close(started)
			<-release
			w.WriteHeader(http.StatusOK)
			if _, err := w.Write([]byte("done")); err != nil {
				return
			}
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	log := newChanLogger()
	addr, done := startTestRun(t, ctx, h, testShutdownTimeout, log)

	type result struct {
		status int
		body   string
		err    error
	}
	resCh := make(chan result, 1)
	go func() {
		resp, err := newTestClient().Get("http://" + addr + "/slow")
		if err != nil {
			resCh <- result{err: err}
			return
		}
		defer func() { _ = resp.Body.Close() }()
		b, err := io.ReadAll(resp.Body)
		resCh <- result{status: resp.StatusCode, body: string(b), err: err}
	}()

	select {
	case <-started:
	case <-time.After(guard):
		t.Fatal("handler did not start")
	}

	cancel()
	select {
	case <-log.shutdownLogged:
	case <-time.After(guard):
		t.Fatal("shutdown was not started")
	}

	// Shutdown closes the listener shortly after; poll (no sleep) until a dial fails.
	deadline := time.Now().Add(guard)
	for {
		c, err := net.DialTimeout("tcp", addr, guard)
		if err != nil {
			break
		}
		_ = c.Close()
		if time.Now().After(deadline) {
			t.Fatal("new connections still accepted after shutdown started")
		}
		runtime.Gosched()
	}

	select {
	case err := <-done:
		t.Fatalf("run returned (%v) while request still in flight", err)
	default:
	}

	close(release)

	select {
	case r := <-resCh:
		if r.err != nil {
			t.Fatalf("in-flight request failed: %v", r.err)
		}
		if r.status != http.StatusOK || r.body != "done" {
			t.Fatalf("got %d %q, want 200 \"done\"", r.status, r.body)
		}
	case <-time.After(guard):
		t.Fatal("client got no response")
	}

	if err := waitResult(t, done); err != nil {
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
		case <-time.After(guard):
		}
	})
	addr, done := startTestRun(t, ctx, h, 50*time.Millisecond, newChanLogger())

	clientDone := make(chan struct{})
	go func() {
		defer close(clientDone)
		resp, err := newTestClient().Get("http://" + addr + "/slow")
		if err == nil {
			_ = resp.Body.Close()
		}
	}()

	select {
	case <-started:
	case <-time.After(guard):
		t.Fatal("handler did not start")
	}
	cancel()

	err := waitResult(t, done)
	if err == nil || !strings.Contains(err.Error(), "server shutdown:") {
		t.Fatalf("error = %v, want it to contain \"server shutdown:\"", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want it to wrap context.DeadlineExceeded", err)
	}

	select {
	case <-ctxDone:
	case <-time.After(guard):
		t.Fatal("handler context was not cancelled after forced close")
	}
	select {
	case <-clientDone:
	case <-time.After(guard):
		t.Fatal("client request hung")
	}
}

func TestRun_AlreadyCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	a := newTestAPI(freePort(t), testShutdownTimeout, newChanLogger())
	if err := waitResult(t, startRun(ctx, a, http.NotFoundHandler())); err != nil {
		t.Fatalf("run returned %v, want nil", err)
	}
}

func TestRun_PortInUse(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() { _ = ln.Close() }()
	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("listener addr is %T, want *net.TCPAddr", ln.Addr())
	}

	a := newTestAPI(tcpAddr.Port, testShutdownTimeout, newChanLogger())
	err = waitResult(t, startRun(context.Background(), a, http.NotFoundHandler()))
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
