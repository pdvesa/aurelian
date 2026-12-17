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
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Pool limits (D15).
const (
	// maxConns keeps the API and the SMS worker well under Postgres' default of 100 connections.
	maxConns int32 = 10
	// maxConnIdleTime releases connections that a quiet period no longer needs.
	maxConnIdleTime = 5 * time.Minute
	// maxConnLifetime recycles connections so a dead or stale one doesn't live forever.
	maxConnLifetime = time.Hour
	// connectTimeout bounds every new connection and the first ping, so a hung connect
	// can't hold a pool slot for pgx's default 2 minutes.
	connectTimeout = 5 * time.Second
	// statementMargin is added to HTTP_TIMEOUT for statement_timeout, so a slow request
	// ends with the request deadline first and not as a 500.
	statementMargin = 5 * time.Second
)

// poolConfig builds the pool settings from cfg without touching the network.
func poolConfig(cfg config.Config) (*pgxpool.Config, error) {
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(cfg.DB.User, cfg.DB.Password.Reveal()),
		Host:     net.JoinHostPort(cfg.DB.Address, strconv.Itoa(cfg.DB.Port)),
		Path:     "/" + cfg.DB.Name,
		RawQuery: "sslmode=disable",
	}

	pc, err := pgxpool.ParseConfig(u.String())
	if err != nil {
		return nil, fmt.Errorf("pgxpool.ParseConfig: %w", err)
	}

	pc.ConnConfig.ConnectTimeout = connectTimeout
	pc.MaxConns = maxConns
	pc.MaxConnIdleTime = maxConnIdleTime
	pc.MaxConnLifetime = maxConnLifetime
	pc.ConnConfig.RuntimeParams["statement_timeout"] = strconv.FormatInt((cfg.HTTP.Timeout + statementMargin).Milliseconds(), 10)

	return pc, nil
}

// NewPGXPool creates and pings a pgxpool connection pool with fixed size limits.
// statement_timeout is the backstop that ends a hanging query, which matters for
// background work that has no client to disconnect (D15).
func NewPGXPool(cfg config.Config, log logging.Logger) (*pgxpool.Pool, error) {
	if log == nil {
		panic("no nils please")
	}

	pc, err := poolConfig(cfg)
	if err != nil {
		log.Error("invalid db config", "err", err)
		return nil, err
	}

	// Creating the pool opens no connection (MinConns is 0), so the ping is the first one.
	db, err := pgxpool.NewWithConfig(context.Background(), pc)
	if err != nil {
		log.Error("unable to create db connection pool", "err", err)
		return nil, fmt.Errorf("pgxpool.NewWithConfig: %w", err)
	}

	pingCtx, cancelPing := context.WithTimeout(context.Background(), connectTimeout)
	defer cancelPing()

	err = db.Ping(pingCtx)
	if err != nil {
		log.Error("unable to ping db", "err", err)
		db.Close()
		return nil, fmt.Errorf("db.Ping: %w", err)
	}

	return db, nil
}
