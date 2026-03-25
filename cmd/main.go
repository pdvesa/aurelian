package main

import (
	"flag"
	"log/slog"
	"os"

	"aurelian/config"
	"aurelian/internal/logging"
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

	api := api{config: cfg, logger: log}
	err = api.run(api.setup()) // idk feels wrong to not have usable instance after "ctor"
	if err != nil {
		log.Error("i hold places", "error", err)
		os.Exit(1)
		// separate runtime and startup errors (guess db conn most likely error here for start)
		// also retry connection etc in future mon
	}
}
