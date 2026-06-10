package main

import (
	"aurelian/config"
	"aurelian/internal/contact"
	"aurelian/internal/group"
	"aurelian/internal/logging"
	"aurelian/internal/middleware"
	"aurelian/internal/sms"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"
)

// could test one handler layer to be changed to diffirent server protocol in future (for fun)

// the db connection could be abstracted away with sql.DB but that does not seem necessery
type api struct {
	config   config.Config
	database *pgxpool.Pool
	logger   logging.Logger
}

// any checks here?
func (a *api) setup() http.Handler {
	mux := http.NewServeMux()

	// could make status endpoint check db health also
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	// setup groups and endpoints
	groupRepo := group.NewPGXRepository(a.database, a.logger)
	groupService := group.NewService(groupRepo, a.logger)
	groupHandler := group.NewHandler(groupService, a.logger)

	mux.HandleFunc("POST /groups", groupHandler.CreateGroup)
	mux.HandleFunc("GET /groups", groupHandler.ListGroup)
	mux.HandleFunc("GET /groups/{id}", groupHandler.FindGroup)
	mux.HandleFunc("DELETE /groups/{id}", groupHandler.DeleteGroup)
	mux.HandleFunc("PUT /groups/{id}", groupHandler.UpdateGroup)

	// setup contacts and endpoints
	contactRepo := contact.NewPGXRepository(a.database, a.logger)
	contactService := contact.NewService(contactRepo, a.logger)
	contactHandler := contact.NewHandler(contactService, a.logger)

	mux.HandleFunc("POST /contacts", contactHandler.CreateContact)
	mux.HandleFunc("GET /contacts", contactHandler.ListContact)
	mux.HandleFunc("GET /contacts/{id}", contactHandler.FindContact)
	mux.HandleFunc("DELETE /contacts/{id}", contactHandler.DeleteContact)
	mux.HandleFunc("PUT /contacts/{id}", contactHandler.UpdateContact)

	// group membership operations
	mux.HandleFunc("POST /groups/{groupId}/contacts/{contactId}", groupHandler.AddContact)
	mux.HandleFunc("DELETE /groups/{groupId}/contacts/{contactId}", groupHandler.RemoveContact)
	mux.HandleFunc("GET /groups/{id}/contacts", groupHandler.ListContact) // maybe naming is confusing
	mux.HandleFunc("GET /contacts/{id}/groups", contactHandler.ListGroup) // vaikka sama

	// optionals if the emperor wills it
	// check if contact in group?
	// mux.HandleFunc("POST /groups/{id}/contacts/bulk", groupHandler.AddContactToGroupBulk)
	// mux.HandleFunc("DELETE /groups/{id}/contacts/bulk", groupHandler.RemoveContactFromGroupBulk)

	// setup sms and endpoint(s)
	// now the address, name etc. are configable, in reality i guess have multiple providers and choose which ones are used from config
	smsGateway := sms.NewGenericGateway(a.config.Gateway, a.logger)
	smsRepo := sms.NewPGXRepository(a.database, a.logger)
	smsService := sms.NewService(smsGateway, smsRepo, a.logger)
	smsHandler := sms.NewHandler(smsService, a.logger)

	mux.HandleFunc("POST /send_sms", smsHandler.SendSMS)

	var handler http.Handler = mux
	handler = middleware.Log(handler, a.logger)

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
	return fmt.Errorf("ListenAndServe: %w", server.ListenAndServe())
}
