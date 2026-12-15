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

func listen(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	return ln
}

func startServe(ctx context.Context, h http.Handler, ln net.Listener, log *chanLogger) <-chan error {
	done := make(chan error, 1)
	go func() {
		done <- serve(ctx, &http.Server{Handler: h, ReadHeaderTimeout: guard}, ln, log, testShutdownTimeout)
	}()
	return done
}

func waitResult(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(guard):
		t.Fatal("serve did not return in time")
		return nil
	}
}

func TestServe_CleanShutdown(t *testing.T) {
	ln := listen(t)
	addr := ln.Addr().String()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	done := startServe(ctx, h, ln, newChanLogger())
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
		t.Fatalf("serve returned %v, want nil", err)
	}

	resp, err = client.Get("http://" + addr + "/")
	if err == nil {
		_ = resp.Body.Close()
		t.Fatal("GET after shutdown succeeded, want connection error")
	}
}

func TestServe_InFlightRequestCompletes(t *testing.T) {
	ln := listen(t)
	addr := ln.Addr().String()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	started := make(chan struct{})
	release := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		w.WriteHeader(http.StatusOK)
		if _, err := w.Write([]byte("done")); err != nil {
			return
		}
	})
	srv := &http.Server{Handler: h, ReadHeaderTimeout: guard}
	shutdownStarted := make(chan struct{})
	srv.RegisterOnShutdown(func() { close(shutdownStarted) })
	done := make(chan error, 1)
	go func() { done <- serve(ctx, srv, ln, newChanLogger(), testShutdownTimeout) }()

	type result struct {
		status int
		body   string
		err    error
	}
	resCh := make(chan result, 1)
	go func() {
		resp, err := newTestClient().Get("http://" + addr + "/")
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
	case <-shutdownStarted:
	case <-time.After(guard):
		t.Fatal("srv.Shutdown was not called")
	}

	select {
	case err := <-done:
		t.Fatalf("serve returned (%v) while request still in flight", err)
	default:
	}

	// Shutdown closes listeners right after running OnShutdown hooks, so poll
	// (no sleep) until a new dial fails; the request is still in flight.
	dialDeadline := time.Now().Add(guard)
	for {
		c, err := net.DialTimeout("tcp", addr, guard)
		if err != nil {
			break
		}
		_ = c.Close()
		if time.Now().After(dialDeadline) {
			t.Fatal("new connections still accepted after shutdown started")
		}
		runtime.Gosched()
	}

	select {
	case err := <-done:
		t.Fatalf("serve returned (%v) while request still in flight", err)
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
		t.Fatalf("serve returned %v, want nil", err)
	}
}

func TestServe_ServeError(t *testing.T) {
	ln := listen(t)
	if err := ln.Close(); err != nil {
		t.Fatalf("close listener: %v", err)
	}

	done := startServe(context.Background(), http.NotFoundHandler(), ln, newChanLogger())
	err := waitResult(t, done)
	if err == nil {
		t.Fatal("serve returned nil, want error")
	}
	if !strings.Contains(err.Error(), "serve:") {
		t.Fatalf("error = %q, want it to contain \"serve:\"", err)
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

func TestServe_ShutdownTimeoutForcesClose(t *testing.T) {
	ln := listen(t)
	addr := ln.Addr().String()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	started := make(chan struct{})
	ctxDone := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		select {
		case <-r.Context().Done():
			close(ctxDone)
		case <-time.After(guard):
		}
	})
	done := make(chan error, 1)
	go func() {
		done <- serve(ctx, &http.Server{Handler: h, ReadHeaderTimeout: guard}, ln, newChanLogger(), 50*time.Millisecond)
	}()

	clientDone := make(chan struct{})
	go func() {
		defer close(clientDone)
		resp, err := newTestClient().Get("http://" + addr + "/")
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
	if strings.Contains(err.Error(), "serve:") {
		t.Fatalf("error = %v, should not contain a serve error", err)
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

func TestServe_AlreadyCancelledContext(t *testing.T) {
	ln := listen(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	done := startServe(ctx, http.NotFoundHandler(), ln, newChanLogger())
	if err := waitResult(t, done); err != nil {
		t.Fatalf("serve returned %v, want nil", err)
	}
}

func TestRun_PortInUse(t *testing.T) {
	ln := listen(t)
	defer func() { _ = ln.Close() }()
	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("listener addr is %T, want *net.TCPAddr", ln.Addr())
	}

	a := &api{
		config: config.Config{HTTP: config.HTTPConfig{Address: "127.0.0.1", Port: tcpAddr.Port, Timeout: time.Second}},
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	err := a.run(context.Background(), http.NotFoundHandler())
	if err == nil || !strings.Contains(err.Error(), "listen:") {
		t.Fatalf("error = %v, want it to contain \"listen:\"", err)
	}
}
