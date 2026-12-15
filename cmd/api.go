package main

import (
	"aurelian/config"
	"aurelian/internal/contact"
	"aurelian/internal/group"
	"aurelian/internal/logging"
	"aurelian/internal/middleware"
	"aurelian/internal/sms"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	readHeaderTimeout      = 5 * time.Second
	idleTimeout            = 120 * time.Second
	maxHeaderBytes         = 16 << 10
	defaultShutdownTimeout = 15 * time.Second
)

type api struct {
	config   config.Config
	database *pgxpool.Pool
	logger   logging.Logger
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
	handler = middleware.Log(handler, a.logger)

	return handler
}

func (a *api) newServer(h http.Handler) *http.Server {
	return &http.Server{
		Addr:              net.JoinHostPort(a.config.HTTP.Address, strconv.Itoa(a.config.HTTP.Port)),
		Handler:           h,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       a.config.HTTP.Timeout,
		WriteTimeout:      a.config.HTTP.Timeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
	}
}

// serve runs srv on ln until ctx is done, then shuts it down gracefully.
// It returns nil after a clean shutdown, a wrapped error if in-flight requests
// did not finish within shutdownTimeout or if Serve failed on its own (both
// errors are joined if both happened). After a shutdown timeout the remaining
// connections are closed forcibly. http.ErrServerClosed is never returned.
func serve(ctx context.Context, srv *http.Server, ln net.Listener, log logging.Logger, shutdownTimeout time.Duration) error {
	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Serve(ln)
	}()

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve: %w", err)
		}
		return nil
	case <-ctx.Done():
	}

	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	shutdownErr := srv.Shutdown(shutdownCtx)
	if shutdownErr != nil {
		// Shutdown doesn't cancel in-flight requests; Close drops their connections,
		// which cancels r.Context() so pgx releases its connections and db.Close() returns.
		if closeErr := srv.Close(); closeErr != nil {
			log.Warn("force close failed", "error", closeErr)
		}
	}
	serveErr := <-errCh // Serve returns as soon as Shutdown or Close is called
	if serveErr != nil && errors.Is(serveErr, http.ErrServerClosed) {
		serveErr = nil
	}

	switch {
	case serveErr != nil && shutdownErr != nil:
		return errors.Join(fmt.Errorf("serve: %w", serveErr), fmt.Errorf("server shutdown: %w", shutdownErr))
	case serveErr != nil:
		return fmt.Errorf("serve: %w", serveErr)
	case shutdownErr != nil:
		return fmt.Errorf("server shutdown: %w", shutdownErr)
	}
	return nil
}

func (a *api) run(ctx context.Context, h http.Handler) error {
	srv := a.newServer(h)

	ln, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}

	a.logger.Info("server listening", "address", srv.Addr)
	return serve(ctx, srv, ln, a.logger, defaultShutdownTimeout)
}
