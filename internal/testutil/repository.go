// Package testutil provides shared helpers for integration tests.
package testutil

import (
	"aurelian/config"
	"aurelian/internal/logging"
	"aurelian/internal/repository"
	"context"
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// i just call pgxpool because everything is setup in env
func NewTestPGXPool(log logging.Logger) (*pgxpool.Pool, error) {
	port, err := strconv.Atoi(os.Getenv("DB_PORT"))
	if err != nil {
		return nil, fmt.Errorf("DB_PORT must be an integer: %w", err)
	}
	cfg := config.Config{
		DB: config.DBConfig{
			Address:  os.Getenv("DB_HOST"),
			Port:     port,
			User:     os.Getenv("DB_USER"),
			Password: config.Secret(os.Getenv("DB_PASS")),
			Name:     os.Getenv("DB_NAME"),
		},
	}
	pool, err := repository.NewPGXPool(cfg, log)
	if err != nil {
		return nil, fmt.Errorf("NewPGXPool: %w", err)
	}
	return pool, nil
}

func Truncate(t *testing.T, pool *pgxpool.Pool, table string) {
	t.Helper()
	_, err := pool.Exec(context.Background(), fmt.Sprintf("TRUNCATE TABLE %s CASCADE", table))
	if err != nil {
		t.Fatalf("truncate %s: %v", table, err)
	}
}
