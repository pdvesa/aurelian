// Package middleware basically wrappers for http handle
// logging etc usless, if expanded to rate limit etc use actual package :)()()()
package middleware

import (
	"log/slog"
	"net/http"
	"time"
)

type logger interface {
	SetLogger()
}

type service interface {
	LogMethod() error
	LogPath() error
	LogTime() error
	LogDuration() error
}

func Log(l *slog.Logger, n http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		n.ServeHTTP(w, r)

		l.Info("request",
			slog.String("method", r.Method),
			slog.String("path", r.URL.Path),
			slog.Time("calltime", start),
			slog.Duration("duration", time.Since(start)),
		)
	})
} // setup logger interface and instance in main and the main config there
// use defer
// if more middleware use chi
// i guess settign up config instance in main couples all users but as long as these are internal no need to make interface per package
// actually need to decouple if we want other pointers than slog
