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

func main() {
	flag.Parse()

	log := logging.NewSlogLogger(*debug)
	// global setup for NewConfig() im not passing logger for every config func
	slog.SetDefault(log)

	cfg, err := config.NewConfig()
	if err != nil {
		log.Error("unable to launch service, invalid configuration", "error", err)
		os.Exit(1)
	}

	db, err := repository.NewPGXPool(cfg, log)
	if err != nil {
		os.Exit(1) // check what happens to db in case of ping exit, could print error here also
	}
	defer db.Close()

	api := api{config: cfg, database: db, logger: log}
	err = api.run(api.setup()) // idk feels wrong to not have usable instance after "ctor"
	// i guess this is idiomatic go but i would just like to call ctor and have working instance with verified config (no calls here to verify)
	if err != nil {
		log.Error("i hold places", "error", err)
		os.Exit(1)
		// separate runtime and startup errors (guess db conn most likely error here for start)
		// also retry connection etc in future mon
	} // could technically func New(cfg *config.Config, (repo also here) log *slog.Logger) (*api, error)
}
