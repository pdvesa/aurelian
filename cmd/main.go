package main

import (
	"flag"
	"log/slog"
	"os"

	"aurelian/config"
)

var debug = flag.Bool("debug", false, "enable debug info")

func main() {
	flag.Parse()

	if *debug {
		slog.Info("debug info enabled")
		slog.SetLogLoggerLevel(slog.LevelDebug)
	}

	cfg, err := config.NewConfig()
	if err != nil {
		slog.Error("unable to launch service, invalid configuration", "error", err)
		os.Exit(1)
	}

	api := api{config: cfg}
	err = api.run(api.setup()) // idk feels wrong to not have usable instance after "ctor"
	if err != nil {
		slog.Error("i hold places", "error", err)
		os.Exit(1)
		// separate runtime and startup errors (guess db conn most likely error here for start)
		// also retry connection etc in future mon
	}
}
