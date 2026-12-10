// Package contact handles CRUD for contacts and their group memberships.
package contact

import (
	"aurelian/internal/logging"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/google/uuid"
)

const (
	MaxPhonenumberLength = 30  // from migrations
	MaxUsernameLength    = 255 // from migrations
)

// requestBody lists the types a handler may decode from a request body.
type requestBody interface {
	CreateContactRequest | UpdateContactRequest
}

// decodeJSON decodes a single JSON value of type T, rejecting unknown fields and
// trailing data. On error it returns the zero value of T.
func decodeJSON[T requestBody](r *http.Request) (T, error) {
	var zero T
	var v T
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return zero, fmt.Errorf("decodeJSON: %w", err)
	}
	err := dec.Decode(&struct{}{})
	if errors.Is(err, io.EOF) {
		return v, nil
	}
	if err == nil {
		return zero, errors.New("decodeJSON: unexpected trailing data")
	}
	return zero, fmt.Errorf("decodeJSON: unexpected trailing data: %w", err)
}

type handler struct {
	svc service
	log logging.Logger
}

func NewHandler(s service, l logging.Logger) *handler {
	if s == nil || l == nil {
		panic("i hate you")
	}

	return &handler{
		svc: s,
		log: l,
	}
}

// CreateContact godoc
//
//	@Summary		Create a contact
//	@Description	Creates a new contact with a name and phone number. Returns the new contact's UUID. The number is normalized to E.164 (spaces, dashes, dots and parentheses removed, a "(0)" after the country code is removed, a leading 00 becomes +); names are trimmed.
//	@Tags			contacts
//	@Accept			json
//	@Produce		json
//	@Param			request	body		CreateContactRequest	true	"Contact details"
//	@Success		201		{string}	string					"Contact UUID"
//	@Failure		400		{object}	ErrorResponse			"Invalid JSON (unknown fields or trailing data rejected), or an invalid name or number"
//	@Failure		500		{object}	ErrorResponse			"Internal server error"
//	@Router			/contacts [post]
func (h *handler) CreateContact(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	req, err := decodeJSON[CreateContactRequest](r)
	if err != nil {
		h.handleError(w, errors.Join(ErrInvalidJSON, err))
		return
	}

	contact, err := h.svc.createContact(r.Context(), req)
	if err != nil {
		h.handleError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	err = json.NewEncoder(w).Encode(contact.ID)
	if err != nil {
		h.log.Error("failed to encode json", "error", err)
	}
}

// ListContact godoc
//
//	@Summary		List all contacts
//	@Description	Returns all contacts ordered by name.
//	@Tags			contacts
//	@Produce		json
//	@Success		200	{array}		Contact			"List of contacts"
//	@Failure		500	{object}	ErrorResponse	"Internal server error"
//	@Router			/contacts [get]
func (h *handler) ListContact(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	contacts, err := h.svc.listContact(r.Context())
	if err != nil {
		h.handleError(w, err)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	err = json.NewEncoder(w).Encode(contacts)
	if err != nil {
		h.log.Error("failed to encode json", "error", err)
	}
}

// FindContact godoc
//
//	@Summary		Get a contact
//	@Description	Returns a single contact by UUID.
//	@Tags			contacts
//	@Produce		json
//	@Param			id	path		string			true	"Contact UUID"
//	@Success		200	{object}	Contact			"Contact details"
//	@Failure		400	{object}	ErrorResponse	"Invalid UUID"
//	@Failure		404	{object}	ErrorResponse	"Contact not found"
//	@Failure		500	{object}	ErrorResponse	"Internal server error"
//	@Router			/contacts/{id} [get]
func (h *handler) FindContact(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		h.handleError(w, errors.Join(ErrInvalidContactID, err))
		return
	}

	contact, err := h.svc.findContact(r.Context(), id)
	if err != nil {
		h.handleError(w, err)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	err = json.NewEncoder(w).Encode(contact)
	if err != nil {
		h.log.Error("failed to encode json", "error", err)
	}
}

// DeleteContact godoc
//
//	@Summary		Delete a contact
//	@Description	Deletes a contact by UUID. Also removes the contact from all group memberships via cascade.
//	@Tags			contacts
//	@Param			id	path	string	true	"Contact UUID"
//	@Success		204	"No content"
//	@Failure		400	{object}	ErrorResponse	"Invalid UUID"
//	@Failure		404	{object}	ErrorResponse	"Contact not found"
//	@Failure		500	{object}	ErrorResponse	"Internal server error"
//	@Router			/contacts/{id} [delete]
func (h *handler) DeleteContact(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		h.handleError(w, errors.Join(ErrInvalidContactID, err))
		return
	}

	err = h.svc.deleteContact(r.Context(), id)
	if err != nil {
		h.handleError(w, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// UpdateContact godoc
//
//	@Summary		Update a contact
//	@Description	Full replacement of name and phone number for the given contact UUID. The number is normalized to E.164 (spaces, dashes, dots and parentheses removed, a "(0)" after the country code is removed, a leading 00 becomes +); names are trimmed.
//	@Tags			contacts
//	@Accept			json
//	@Produce		json
//	@Param			id		path		string				true	"Contact UUID"
//	@Param			request	body		UpdateContactRequest	true	"Updated contact fields"
//	@Success		200		{object}	Contact				"Updated contact"
//	@Failure		400		{object}	ErrorResponse		"Invalid UUID, invalid JSON (unknown fields or trailing data rejected), or an invalid name or number"
//	@Failure		404		{object}	ErrorResponse		"Contact not found"
//	@Failure		500		{object}	ErrorResponse		"Internal server error"
//	@Router			/contacts/{id} [put]
func (h *handler) UpdateContact(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		h.handleError(w, errors.Join(ErrInvalidContactID, err))
		return
	}

	req, err := decodeJSON[UpdateContactRequest](r)
	if err != nil {
		h.handleError(w, errors.Join(ErrInvalidJSON, err))
		return
	}

	contact, err := h.svc.updateContact(r.Context(), id, req)
	if err != nil {
		h.handleError(w, err)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	err = json.NewEncoder(w).Encode(contact)
	if err != nil {
		h.log.Error("failed to encode json", "error", err)
	}
}

// ListGroup godoc
//
//	@Summary		List groups for a contact
//	@Description	Returns all groups the given contact is a member of.
//	@Tags			contacts
//	@Produce		json
//	@Param			id	path		string			true	"Contact UUID"
//	@Success		200	{array}		GroupDTO		"Groups the contact belongs to"
//	@Failure		400	{object}	ErrorResponse	"Invalid UUID"
//	@Failure		404	{object}	ErrorResponse	"Contact not found"
//	@Failure		500	{object}	ErrorResponse	"Internal server error"
//	@Router			/contacts/{id}/groups [get]
func (h *handler) ListGroup(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		h.handleError(w, errors.Join(ErrInvalidContactID, err))
		return
	}

	groups, err := h.svc.listGroup(r.Context(), id)
	if err != nil {
		h.handleError(w, err)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	err = json.NewEncoder(w).Encode(groups)
	if err != nil {
		h.log.Error("failed to encode json", "error", err)
	}
}
