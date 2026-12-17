package repository_test

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"aurelian/config"
	"aurelian/internal/repository"
)

// Port 1 has no listener, so the ping fails fast and we reach the logged error.
func TestNewPGXPoolDoesNotLeakSpecialCredentials(t *testing.T) {
	const special = `p@ss:/%w0rd?#`
	cfg := config.Config{DB: config.DBConfig{
		Address: "127.0.0.1", Port: 1, User: "u@ser", Password: config.Secret(special), Name: "db",
	}}
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	pool, err := repository.NewPGXPool(cfg, log)
	if err == nil {
		pool.Close()
		t.Fatal("expected error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "db.Ping") {
		t.Fatalf("expected ping failure, got %q", msg)
	}
	if strings.Contains(msg, "pgxpool.ParseConfig") {
		t.Fatalf("URL parsing failed: %q", msg)
	}
	for name, out := range map[string]string{"error": msg, "log": buf.String()} {
		for _, leak := range []string{special, "p%40ss", "u%40ser:", "u@ser:"} {
			if strings.Contains(out, leak) {
				t.Fatalf("%s leaked %q: %s", name, leak, out)
			}
		}
	}
}
