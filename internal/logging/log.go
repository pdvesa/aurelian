package logging

import (
	"log/slog"
	"os"
)

type Logger interface {
	Info(msg string, args ...any)
	Warn(msg string, args ...any)
	Error(msg string, args ...any)
	Debug(msg string, args ...any)
}

// compiler check for slog
var _ Logger = (*slog.Logger)(nil)

func NewSlogLogger(debug bool) *slog.Logger {
	if debug {
		slog.Info("debug info enabled") // print once from global logger
		return slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
			Level: slog.LevelDebug,
		}))
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, nil))
}
