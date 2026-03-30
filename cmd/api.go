package main

import (
	"aurelian/config"
	"aurelian/internal/group"
	"aurelian/internal/logging"
	"aurelian/internal/middleware"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"
)

type api struct {
	config   config.Config
	database *pgxpool.Pool // i could interface this away but i think that is way too overengineering
	logger   logging.Logger
}

// could also check here if db and gateway active?
// we do wait for db before running
func (a *api) setup() http.Handler {
	mux := http.NewServeMux()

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

	groupRepo := group.NewPGXRepository(a.database, a.logger)
	groupService := group.NewService(groupRepo, a.logger)
	groupHandler := group.NewHandler(groupService, a.logger)

	mux.HandleFunc("POST /groups", groupHandler.CreateGroup)
	mux.HandleFunc("GET /groups", groupHandler.ListGroup)
	mux.HandleFunc("GET /groups/{id}", groupHandler.FindGroup)
	mux.HandleFunc("DEL /groups/{id}", groupHandler.DeleteGroup)
	mux.HandleFunc("PUT /groups/{id}", groupHandler.UpdateGroup) // could do patch also

	var handler http.Handler = mux
	handler = middleware.Log(handler, a.logger)
	// could add more middleware here but i think more advanced ones will come from package :)()

	return handler
}

func (a *api) run(h http.Handler) error {
	server := http.Server{
		Addr:         fmt.Sprintf("%s:%d", a.config.HTTP.Address, a.config.HTTP.Port),
		Handler:      h,
		ReadTimeout:  a.config.HTTP.Timeout,
		WriteTimeout: a.config.HTTP.Timeout,
		IdleTimeout:  a.config.HTTP.Timeout,
	}

	a.logger.Info("server listening", "address", server.Addr)
	return server.ListenAndServe()
}
