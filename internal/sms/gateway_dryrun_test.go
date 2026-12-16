package sms

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/uuid"
)

/* HELPERS */

// newDebugLogger returns a logger that writes everything, Debug included, into a buffer.
func newDebugLogger() (*slog.Logger, *bytes.Buffer) {
	buf := new(bytes.Buffer)
	handler := slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug})
	return slog.New(handler), buf
}

/* TESTS */

func TestNewDryrunGateway(t *testing.T) {
	t.Run("panics without a logger", func(t *testing.T) {
		defer func() {
			if recover() == nil {
				t.Fatal("NewDryrunGateway(nil) did not panic")
			}
		}()
		NewDryrunGateway(nil)
	})

	t.Run("logs one warning when created", func(t *testing.T) {
		logger, buf := newDebugLogger()

		NewDryrunGateway(logger)

		got := buf.String()
		if strings.Count(got, "\n") != 1 {
			t.Fatalf("want exactly one log line, got %q", got)
		}
		if !strings.Contains(got, "level=WARN") || !strings.Contains(got, `msg="dry-run gateway: no SMS will be sent"`) {
			t.Errorf("log %q is not the expected warning", got)
		}
	})
}

func TestDryrunGateway(t *testing.T) {
	t.Run("name is dryrun", func(t *testing.T) {
		logger, _ := newDebugLogger()
		g := NewDryrunGateway(logger)

		if got := g.name(); got != "dryrun" {
			t.Fatalf("name() = %q, want dryrun", got)
		}
	})

	t.Run("send returns a dryrun- prefixed uuid and no error", func(t *testing.T) {
		logger, _ := newDebugLogger()
		g := NewDryrunGateway(logger)

		res, err := g.send(context.Background(), outboundSMS{From: "+15550001111", To: "+15550002222", Body: "hello"})

		if err != nil {
			t.Fatalf("send() error = %v", err)
		}
		rest, ok := strings.CutPrefix(res.ProviderMessageID, "dryrun-")
		if !ok {
			t.Fatalf("ProviderMessageID %q does not start with dryrun-", res.ProviderMessageID)
		}
		if _, err := uuid.Parse(rest); err != nil {
			t.Fatalf("ProviderMessageID rest %q is not a UUID: %v", rest, err)
		}
	})

	t.Run("two sends return different ids", func(t *testing.T) {
		logger, _ := newDebugLogger()
		g := NewDryrunGateway(logger)
		msg := outboundSMS{From: "+15550001111", To: "+15550002222", Body: "hello"}

		first, err1 := g.send(context.Background(), msg)
		second, err2 := g.send(context.Background(), msg)

		if err1 != nil || err2 != nil {
			t.Fatalf("send() errors = %v, %v", err1, err2)
		}
		if first.ProviderMessageID == second.ProviderMessageID {
			t.Fatalf("both sends returned %q", first.ProviderMessageID)
		}
	})

	t.Run("debug log has the length in characters and no number or body", func(t *testing.T) {
		logger, buf := newDebugLogger()
		g := NewDryrunGateway(logger)
		buf.Reset() // drop the creation warning
		// 4 characters, 9 bytes: a, ä (2 bytes), emoji (4 bytes), b
		body := "aä😀b"

		_, err := g.send(context.Background(), outboundSMS{From: "+15550001111", To: "+15550002222", Body: body})

		if err != nil {
			t.Fatalf("send() error = %v", err)
		}
		got := buf.String()
		if !strings.Contains(got, "level=DEBUG") || !strings.Contains(got, "length=4") {
			t.Errorf("log %q does not have a debug line with length=4", got)
		}
		for _, secret := range []string{"+15550001111", "+15550002222", body} {
			if strings.Contains(got, secret) {
				t.Errorf("log %q contains personal data %q", got, secret)
			}
		}
	})
}
