package main

import (
	"aurelian/config"
	"aurelian/internal/contact"
	"aurelian/internal/group"
	"aurelian/internal/logging"
	"aurelian/internal/middleware"
	"aurelian/internal/sms"
	"context"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Server limits (D13, D14). Constants, not config: they don't differ between environments.
// HTTP_TIMEOUT (config) is the limit per request; ReadTimeout and WriteTimeout follow from it.
const (
	writeMargin       = 5 * time.Second   // on top of HTTP_TIMEOUT, so the timeout error still reaches the client
	readHeaderTimeout = 5 * time.Second   // slow or stuck clients
	idleTimeout       = 120 * time.Second // unused keep-alive connections
	maxHeaderBytes    = 16 << 10          // 16 KiB
	shutdownTimeout   = 15 * time.Second  // must fit in stop_grace_period (docker-compose.yml) THIS INTO HTTPCONFIG even if we keep it constant
)

type api struct {
	config   config.Config
	database *pgxpool.Pool
	logger   logging.Logger

	shutdownTimeout time.Duration
}

func (a *api) setup() http.Handler {
	mux := http.NewServeMux()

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
	// mux.HandleFunc("POST /groups/{id}/contacts/bulk", groupHandler.AddContactToGroupBulk)
	// mux.HandleFunc("DELETE /groups/{id}/contacts/bulk", groupHandler.RemoveContactFromGroupBulk)

	// setup sms and endpoint(s)
	// now the address, name etc. are configable, in reality i guess choose the provider(s) from config
	smsGateway := sms.NewGenericGateway(a.config.Gateway, a.logger)
	smsRepo := sms.NewPGXRepository(a.database, a.logger)
	smsService := sms.NewService(smsGateway, smsRepo, a.logger)
	smsHandler := sms.NewHandler(smsService, a.logger)

	mux.HandleFunc("POST /send_sms", smsHandler.SendSMS)

	var handler http.Handler = mux
	handler = middleware.Deadline(handler, a.config.HTTP.Timeout, a.logger)
	handler = middleware.SameOrigin(handler, a.logger)
	handler = middleware.Log(handler, a.logger)

	return handler
}

func (a *api) newServer(h http.Handler) *http.Server {
	return &http.Server{
		Addr:              net.JoinHostPort(a.config.HTTP.Address, strconv.Itoa(a.config.HTTP.Port)),
		Handler:           h,
		ReadTimeout:       a.config.HTTP.Timeout,
		WriteTimeout:      a.config.HTTP.Timeout + writeMargin,
		IdleTimeout:       idleTimeout,
		ReadHeaderTimeout: readHeaderTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
	}
}

// run serves h until ctx is done, then shuts down gracefully: no new connections, and
// up to a.shutdownTimeout for running requests. ListenAndServe returns as soon as Shutdown
// is called, so it runs in a goroutine and run returns only when Shutdown has finished.
func (a *api) run(ctx context.Context, h http.Handler) error {
	srv := a.newServer(h)

	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()
	a.logger.Info("server starting at", "address", srv.Addr)

	// could technically have race cond for logs
	select {
	case err := <-errCh: // couldn't start, e.g. port in use
		return fmt.Errorf("listen: %w", err)
	case <-ctx.Done():
	}

	a.logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), a.shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		// Shutdown doesn't cancel running requests. Close drops their connections, which
		// cancels r.Context(), so pgx releases its connections and db.Close() returns.
		_ = srv.Close()
		return fmt.Errorf("server shutdown: %w", err)
	}
	return nil
}
