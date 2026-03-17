package main

import (
	"fmt"
	"log/slog"
	"net/http"

	"aurelian/config"
	"aurelian/internal/group"
)

type api struct {
	config config.Config
	// logger using default slog at least for now
	// db handle here?
}

func (a *api) setup() http.Handler {
	mux := http.NewServeMux()

	// middlewares, logging, maybe rate limit

	// mux.HandleFunc("POST /sendsms", SendSMS)
	// create group
	// (find group)
	// list groups
	// delete group
	// add to group
	// delete from group

	mux.HandleFunc("GET /status", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}) // if db check, other pings etc, make own package

	groupHandler := group.NewHandler(group.NewService())

	mux.HandleFunc("POST /groups", groupHandler.CreateGroup)
	mux.HandleFunc("GET /groups", groupHandler.ListGroup)
	mux.HandleFunc("GET /groups/{id}", groupHandler.FindGroup)
	mux.HandleFunc("DEL /groups/{id}", groupHandler.DeleteGroup)
	mux.HandleFunc("PUT /groups/{id}", groupHandler.UpdateGroup) // could do patch also

	return mux
}

func (a *api) run(h http.Handler) error {
	server := http.Server{
		Addr:         fmt.Sprint(a.config.HTTP.Address, ":", a.config.HTTP.Port),
		Handler:      h,
		ReadTimeout:  a.config.HTTP.Timeout,
		WriteTimeout: a.config.HTTP.Timeout,
		IdleTimeout:  a.config.HTTP.Timeout,
	}

	slog.Info("server listening", "address", server.Addr)
	return server.ListenAndServe()
}
