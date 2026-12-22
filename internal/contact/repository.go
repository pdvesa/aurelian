package contact

import (
	"aurelian/internal/logging"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// this is dependent on callers definition of request which is eh but in this case not world ending
// either make types.go per package or define the needed struct here and map in service so dependency flow is at least in right direction!!!11!!!!
type repository interface {
	createContact(ctx context.Context, req CreateContactRequest) (Contact, error)
	listContact(ctx context.Context) ([]Contact, error)
	findContact(ctx context.Context, id uuid.UUID) (Contact, error)
	deleteContact(ctx context.Context, id uuid.UUID) error
	updateContact(ctx context.Context, id uuid.UUID, req UpdateContactRequest) (Contact, error)
	listGroup(ctx context.Context, id uuid.UUID) ([]GroupDTO, error)
}

var _ repository = (*PGXRepository)(nil)

type PGXRepository struct {
	db  *pgxpool.Pool
	log logging.Logger
}

type Contact struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Number    string    `json:"number"`
	CreatedAt time.Time `json:"created_at"`
}

type GroupDTO struct {
	ID       uuid.UUID `json:"id"`
	SenderID uuid.UUID `json:"sender_id"`
	Name     string    `json:"name"`
}

func NewPGXRepository(db *pgxpool.Pool, log logging.Logger) *PGXRepository {
	if db == nil || log == nil {
		panic("no nils please")
	} // could use default logger if nil
	return &PGXRepository{
		db:  db,
		log: log,
	}
}

func (repo *PGXRepository) createContact(ctx context.Context, req CreateContactRequest) (Contact, error) {
	const query = `
		INSERT INTO contacts (id, name, number, created_at)
		VALUES ($1, $2, $3, NOW())
		RETURNING id, name, number, created_at`

	var contact Contact
	err := repo.db.QueryRow(ctx,
		query,
		uuid.New(), //$1
		req.Name,   //$2
		req.Number, //$3
	).Scan(
		&contact.ID,
		&contact.Name,
		&contact.Number,
		&contact.CreatedAt,
	)
	if err != nil {
		return Contact{}, fmt.Errorf("createContact: %w", err)
	}

	return contact, nil
}

func (repo *PGXRepository) listContact(ctx context.Context) ([]Contact, error) {
	const query = `
		SELECT id, name, number, created_at
		FROM contacts
		ORDER BY name ASC`

	rows, err := repo.db.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("listContact: %w", err)
	}
	defer rows.Close()

	contacts := make([]Contact, 0)
	for rows.Next() {
		var contact Contact
		err = rows.Scan(
			&contact.ID,
			&contact.Name,
			&contact.Number,
			&contact.CreatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("listContact: %w", err)
		}
		contacts = append(contacts, contact)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("listContact: %w", err)
	}

	return contacts, nil
}

func (repo *PGXRepository) findContact(ctx context.Context, id uuid.UUID) (Contact, error) {
	const query = `
		SELECT id, name, number, created_at
		FROM contacts
		WHERE id = $1`

	var contact Contact
	err := repo.db.QueryRow(ctx,
		query,
		id, //$1
	).Scan(
		&contact.ID,
		&contact.Name,
		&contact.Number,
		&contact.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Contact{}, fmt.Errorf("findContact: %w", errNotFound)
		}
		return Contact{}, fmt.Errorf("findContact: %w", err)
	}

	return contact, nil
}

func (repo *PGXRepository) deleteContact(ctx context.Context, id uuid.UUID) error {
	const query = `
		DELETE FROM contacts
		WHERE id = $1`

	ct, err := repo.db.Exec(ctx,
		query,
		id)
	if err != nil {
		return fmt.Errorf("deleteContact: %w", err)
	}

	if ct.RowsAffected() == 0 {
		return fmt.Errorf("deleteContact: %w", errNotFound)
	}

	return nil
}

func (repo *PGXRepository) updateContact(ctx context.Context, id uuid.UUID, req UpdateContactRequest) (Contact, error) {
	const query = `
		UPDATE contacts
		SET name = $2,
		number = $3
		WHERE id = $1
		RETURNING id, name, number, created_at`

	var contact Contact
	err := repo.db.QueryRow(ctx,
		query,
		id,         //$1
		req.Name,   //$2
		req.Number, //$3
	).Scan(
		&contact.ID,
		&contact.Name,
		&contact.Number,
		&contact.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Contact{}, fmt.Errorf("updateContact: %w", errNotFound)
		}
		return Contact{}, fmt.Errorf("updateContact: %w", err)
	}

	return contact, nil
}

func (repo *PGXRepository) listGroup(ctx context.Context, id uuid.UUID) ([]GroupDTO, error) {
	const query = `
		SELECT g.id, g.sender_id, g.name
		FROM contact_groups g
		JOIN contact_group_members cgm ON g.id = cgm.group_id
		WHERE cgm.contact_id = $1
		ORDER BY g.name ASC`

	rows, err := repo.db.Query(ctx,
		query,
		id, //$1
	)
	if err != nil {
		return nil, fmt.Errorf("listGroup: %w", err)
	}
	defer rows.Close()

	groups := make([]GroupDTO, 0)
	for rows.Next() {
		var group GroupDTO
		err = rows.Scan(
			&group.ID,
			&group.SenderID,
			&group.Name,
		)
		if err != nil {
			return nil, fmt.Errorf("listGroup: %w", err)
		}
		groups = append(groups, group)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("listGroup: %w", err)
	}

	return groups, nil
}
