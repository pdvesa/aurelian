// Package repository provides shared database connection setup.
package repository

import (
	"aurelian/config"
	"aurelian/internal/logging"
	"context"
	"fmt"
	"net"
	"net/url"
	"strconv"

	"github.com/jackc/pgx/v5/pgxpool"
)

// NewPGXPool creates and pings a pgxpool connection pool.
// Note: the pool has no per-query timeout configured; slow queries will run until
// the HTTP server's write timeout closes the client connection.
// Use pgxpool.ParseConfig to set pool_max_conn_lifetime / pool_max_conn_idle_time if needed.
func NewPGXPool(cfg config.Config, log logging.Logger) (*pgxpool.Pool, error) {
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(cfg.DB.User, cfg.DB.Password.Reveal()),
		Host:     net.JoinHostPort(cfg.DB.Address, strconv.Itoa(cfg.DB.Port)),
		Path:     "/" + cfg.DB.Name,
		RawQuery: "sslmode=disable",
	}

	db, err := pgxpool.New(context.Background(), u.String())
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
