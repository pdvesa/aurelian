package main

import (
	"aurelian/config"
	"aurelian/internal/logging"
	"aurelian/internal/repository"
	"flag"
	"log/slog"
	"os"
)

var debug = flag.Bool("debug", false, "enable debug info")

// CHECK CTX AND TIMEOUTS, THEY ARE WONKY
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
		// check what happens to db in case of ping exit, could print error here also
		os.Exit(1)
	}
	defer db.Close()

	api := api{config: cfg, database: db, logger: log}
	// i guess this is idiomatic go but i would just like to call ctor and have working instance with verified config (no calls here to verify)
	err = api.run(api.setup())
	if err != nil {
		// sep errors and retries?
		log.Error("i hold places", "error", err)
		os.Exit(1)
	}
}
