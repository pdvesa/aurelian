// Package repository provides shared database connection setup.
package repository

import (
	"aurelian/config"
	"aurelian/internal/logging"
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// NewPGXPool creates and pings a pgxpool connection pool.
// Note: the pool has no per-query timeout configured; slow queries will run until
// the HTTP server's write timeout closes the client connection.
// Use pgxpool.ParseConfig to set pool_max_conn_lifetime / pool_max_conn_idle_time if needed.
func NewPGXPool(cfg config.Config, log logging.Logger) (*pgxpool.Pool, error) {
	databaseURL := fmt.Sprintf(
		"postgres://%s:%s@%s:%d/%s?sslmode=disable",
		cfg.DB.User,
		cfg.DB.Password,
		cfg.DB.Address,
		cfg.DB.Port,
		cfg.DB.Name,
	)
	log.Debug(databaseURL)

	db, err := pgxpool.New(context.Background(), databaseURL)
	if err != nil {
		log.Error("unable to create db connection pool", "err", err)
		return nil, fmt.Errorf("pgxpool.New: %w", err)
	}

	err = db.Ping(context.Background())
	if err != nil {
		log.Error("unable to ping db", "err", err)
		// db.Close()
		return nil, fmt.Errorf("db.Ping: %w", err)
	}

	return db, nil
}
