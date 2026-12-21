// Package logging defines the Logger interface and provides a slog-backed implementation.
package logging

import (
	"log/slog"
	"os"
	"time"

	"github.com/lmittmann/tint"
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
		return slog.New(tint.NewHandler(os.Stderr, &tint.Options{
			Level:      slog.LevelDebug,
			TimeFormat: time.DateTime,
		}))
	}
	return slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{ReplaceAttr: readableDurations}))
}

// readableDurations writes durations as Go duration strings ("1.5ms") instead of nanoseconds (D22).
func readableDurations(_ []string, a slog.Attr) slog.Attr {
	if a.Value.Kind() == slog.KindDuration {
		return slog.String(a.Key, a.Value.Duration().String())
	}
	return a
}
