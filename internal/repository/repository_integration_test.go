//go:build integration

package repository_test

import (
	"context"
	"log/slog"
	"os"
	"strconv"
	"testing"
	"time"

	"aurelian/config"
	"aurelian/internal/repository"
)

func TestNewPGXPoolSetsStatementTimeout(t *testing.T) {
	port, err := strconv.Atoi(os.Getenv("DB_PORT"))
	if err != nil {
		t.Fatalf("DB_PORT must be an integer: %v", err)
	}
	cfg := config.Config{
		DB: config.DBConfig{
			Address:  os.Getenv("DB_HOST"),
			Port:     port,
			User:     os.Getenv("DB_USER"),
			Password: config.Secret(os.Getenv("DB_PASS")),
			Name:     os.Getenv("DB_NAME"),
		},
		HTTP: config.HTTPConfig{Timeout: 10 * time.Second},
	}

	pool, err := repository.NewPGXPool(cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("NewPGXPool: %v", err)
	}
	defer pool.Close()

	var got string
	if err := pool.QueryRow(context.Background(), "SHOW statement_timeout").Scan(&got); err != nil {
		t.Fatalf("SHOW statement_timeout: %v", err)
	}
	// 10 s HTTP timeout + 5 s margin.
	if got != "15s" {
		t.Errorf("statement_timeout = %q, want %q", got, "15s")
	}
}
