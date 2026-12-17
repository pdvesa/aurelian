// Package main is the entry point for the Aurelian API server.
//
// @title           Aurelian API
// @version         0.01
// @description     REST API for managing SMS contacts, groups, and sending messages.
//
// @host      localhost:8080
// @BasePath  /
//
// @contact.name   pdvesa
package main

import (
	"aurelian/config"
	"aurelian/internal/logging"
	"aurelian/internal/repository"
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
)

var debug = flag.Bool("debug", false, "enable debug info")

func main() {
	flag.Parse()

	// global setup is for NewConfig(), not passing logger for every config func
	log := logging.NewSlogLogger(*debug)
	slog.SetDefault(log)

	cfg, err := config.NewConfig()
	if err != nil {
		log.Error("unable to launch service, invalid configuration", "error", err)
		os.Exit(1)
	}

	db, err := repository.NewPGXPool(cfg, log)
	if err != nil {
		os.Exit(1)
	}
	defer db.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	context.AfterFunc(ctx, stop) // after the first signal, a second one exits immediately

	// this could be intentionally broken by passing empty cfg
	app := api{config: cfg, database: db, logger: log}
	if err = app.run(ctx, app.setup()); err != nil {
		log.Error("server stopped", "error", err)
		stop()
		db.Close()
		os.Exit(1)
	}
	log.Info("server stopped")
}
