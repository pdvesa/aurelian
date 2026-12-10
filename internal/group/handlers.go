// Package group handles CRUD for contact groups and group membership operations.
package group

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
	MaxUsernameLength = 255 // from migrations
)

// requestBody lists the types a handler may decode from a request body.
type requestBody interface {
	CreateGroupRequest | UpdateGroupRequest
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

// CreateGroup godoc
//
//	@Summary		Create a group
//	@Description	Creates a contact group owned by the given sender UUID. Returns the new group's UUID. Names are trimmed.
//	@Tags			groups
//	@Accept			json
//	@Produce		json
//	@Param			request	body		CreateGroupRequest	true	"Group details"
//	@Success		201		{string}	string				"Group UUID"
//	@Failure		400		{object}	ErrorResponse		"Invalid JSON (unknown fields or trailing data rejected), or an invalid name or sender_id"
//	@Failure		404		{object}	ErrorResponse		"Sender UUID does not exist"
//	@Failure		500		{object}	ErrorResponse		"Internal server error"
//	@Router			/groups [post]
func (h *handler) CreateGroup(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	req, err := decodeJSON[CreateGroupRequest](r)
	if err != nil {
		h.handleError(w, errors.Join(ErrInvalidJSON, err))
		return
	}

	group, err := h.svc.createGroup(r.Context(), req)
	if err != nil {
		h.handleError(w, err)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	err = json.NewEncoder(w).Encode(group.ID)
	if err != nil {
		h.log.Error("failed to encode json", "error", err)
	}
}

// ListGroup godoc
//
//	@Summary		List all groups
//	@Description	Returns all contact groups ordered by name.
//	@Tags			groups
//	@Produce		json
//	@Success		200	{array}		Group			"List of groups"
//	@Failure		500	{object}	ErrorResponse	"Internal server error"
//	@Router			/groups [get]
func (h *handler) ListGroup(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	groups, err := h.svc.listGroup(r.Context())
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

// FindGroup godoc
//
//	@Summary		Get a group
//	@Description	Returns a single group by UUID.
//	@Tags			groups
//	@Produce		json
//	@Param			id	path		string			true	"Group UUID"
//	@Success		200	{object}	Group			"Group details"
//	@Failure		400	{object}	ErrorResponse	"Invalid UUID"
//	@Failure		404	{object}	ErrorResponse	"Group not found"
//	@Failure		500	{object}	ErrorResponse	"Internal server error"
//	@Router			/groups/{id} [get]
func (h *handler) FindGroup(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		h.handleError(w, errors.Join(ErrInvalidGroupID, err))
		return
	}

	group, err := h.svc.findGroup(r.Context(), id)
	if err != nil {
		h.handleError(w, err)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	err = json.NewEncoder(w).Encode(group)
	if err != nil {
		h.log.Error("failed to encode json", "error", err)
	}
}

// DeleteGroup godoc
//
//	@Summary		Delete a group
//	@Description	Deletes a group by UUID. Membership rows are removed via cascade; contacts themselves are not deleted.
//	@Tags			groups
//	@Param			id	path	string	true	"Group UUID"
//	@Success		204	"No content"
//	@Failure		400	{object}	ErrorResponse	"Invalid UUID"
//	@Failure		404	{object}	ErrorResponse	"Group not found"
//	@Failure		500	{object}	ErrorResponse	"Internal server error"
//	@Router			/groups/{id} [delete]
func (h *handler) DeleteGroup(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		h.handleError(w, errors.Join(ErrInvalidGroupID, err))
		return
	}

	err = h.svc.deleteGroup(r.Context(), id)
	if err != nil {
		h.handleError(w, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// UpdateGroup godoc
//
//	@Summary		Update a group
//	@Description	Full replacement of the group name for the given group UUID. Names are trimmed.
//	@Tags			groups
//	@Accept			json
//	@Produce		json
//	@Param			id		path		string				true	"Group UUID"
//	@Param			request	body		UpdateGroupRequest	true	"Updated group fields"
//	@Success		200		{object}	Group				"Updated group"
//	@Failure		400		{object}	ErrorResponse		"Invalid UUID, invalid JSON (unknown fields or trailing data rejected), or an invalid name"
//	@Failure		404		{object}	ErrorResponse		"Group not found"
//	@Failure		500		{object}	ErrorResponse		"Internal server error"
//	@Router			/groups/{id} [put]
func (h *handler) UpdateGroup(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		h.handleError(w, errors.Join(ErrInvalidGroupID, err))
		return
	}

	req, err := decodeJSON[UpdateGroupRequest](r)
	if err != nil {
		h.handleError(w, errors.Join(ErrInvalidJSON, err))
		return
	}

	group, err := h.svc.updateGroup(r.Context(), id, req)
	if err != nil {
		h.handleError(w, err)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	err = json.NewEncoder(w).Encode(group)
	if err != nil {
		h.log.Error("failed to encode json", "error", err)
	}
}

// AddContact godoc
//
//	@Summary		Add contact to group
//	@Description	Adds an existing contact to a group. Silently succeeds if the membership already exists.
//	@Tags			groups
//	@Param			groupId		path	string	true	"Group UUID"
//	@Param			contactId	path	string	true	"Contact UUID"
//	@Success		204	"No content"
//	@Failure		400	{object}	ErrorResponse	"Invalid UUID"
//	@Failure		404	{object}	ErrorResponse	"Group or contact does not exist"
//	@Failure		500	{object}	ErrorResponse	"Internal server error"
//	@Router			/groups/{groupId}/contacts/{contactId} [post]
func (h *handler) AddContact(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	groupID, err := uuid.Parse(r.PathValue("groupId"))
	if err != nil {
		h.handleError(w, errors.Join(ErrInvalidGroupID, err))
		return
	}

	contactID, err := uuid.Parse(r.PathValue("contactId"))
	if err != nil {
		h.handleError(w, errors.Join(ErrInvalidContactID, err))
		return
	}

	err = h.svc.addContact(r.Context(), groupID, contactID)
	if err != nil {
		h.handleError(w, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// RemoveContact godoc
//
//	@Summary		Remove contact from group
//	@Description	Removes a contact from a group. Returns 404 if the membership does not exist.
//	@Tags			groups
//	@Param			groupId		path	string	true	"Group UUID"
//	@Param			contactId	path	string	true	"Contact UUID"
//	@Success		204	"No content"
//	@Failure		400	{object}	ErrorResponse	"Invalid UUID"
//	@Failure		404	{object}	ErrorResponse	"Membership not found"
//	@Failure		500	{object}	ErrorResponse	"Internal server error"
//	@Router			/groups/{groupId}/contacts/{contactId} [delete]
func (h *handler) RemoveContact(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	groupID, err := uuid.Parse(r.PathValue("groupId"))
	if err != nil {
		h.handleError(w, errors.Join(ErrInvalidGroupID, err))
		return
	}

	contactID, err := uuid.Parse(r.PathValue("contactId"))
	if err != nil {
		h.handleError(w, errors.Join(ErrInvalidContactID, err))
		return
	}

	err = h.svc.removeContact(r.Context(), groupID, contactID)
	if err != nil {
		h.handleError(w, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// ListContact godoc
//
//	@Summary		List contacts in a group
//	@Description	Returns all contacts that are members of the given group.
//	@Tags			groups
//	@Produce		json
//	@Param			id	path		string			true	"Group UUID"
//	@Success		200	{array}		ContactDTO		"Members of the group"
//	@Failure		400	{object}	ErrorResponse	"Invalid UUID"
//	@Failure		404	{object}	ErrorResponse	"Group not found"
//	@Failure		500	{object}	ErrorResponse	"Internal server error"
//	@Router			/groups/{id}/contacts [get]
func (h *handler) ListContact(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		h.handleError(w, errors.Join(ErrInvalidGroupID, err))
		return
	}

	contacts, err := h.svc.listContact(r.Context(), id)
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
