package group

import (
	"aurelian/internal/logging"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const pgForeignKeyViolation = "23503"

func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == pgForeignKeyViolation
}

// this is dependent on callers definition of request which is eh but in this case not world ending
type repository interface {
	createGroup(ctx context.Context, req CreateGroupRequest) (Group, error)
	listGroup(ctx context.Context) ([]Group, error)
	findGroup(ctx context.Context, id uuid.UUID) (Group, error)
	deleteGroup(ctx context.Context, id uuid.UUID) error
	updateGroup(ctx context.Context, id uuid.UUID, req UpdateGroupRequest) (Group, error)

	// join table operations
	addContact(ctx context.Context, groupID, contactID uuid.UUID) error
	removeContact(ctx context.Context, groupID, contactID uuid.UUID) error
	listContact(ctx context.Context, id uuid.UUID) ([]ContactDTO, error)
}

var _ repository = (*PGXRepository)(nil)

type PGXRepository struct {
	db  *pgxpool.Pool
	log logging.Logger
}

type Group struct {
	ID        uuid.UUID `json:"id"`
	SenderID  uuid.UUID `json:"sender_id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

// could use contact from contact package but then dependencys get annoying
// this would be annoying to maintain though if contacts change
// same problem in other package
// also id prolyl not needed

type ContactDTO struct {
	ID     uuid.UUID `json:"id"`
	Name   string    `json:"name"`
	Number string    `json:"number"`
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

// this is now coupled to CreateGroupRequest, idk if worst thing ever
func (repo *PGXRepository) createGroup(ctx context.Context, req CreateGroupRequest) (Group, error) {
	const query = `
		INSERT INTO contact_groups (id, sender_id, name, created_at)
		VALUES ($1, $2, $3, NOW())
		RETURNING id, sender_id, name, created_at`

	var group Group
	err := repo.db.QueryRow(ctx,
		query,
		uuid.New(),   //$1
		req.SenderID, //$2
		req.Name,     //$3
	).Scan(
		&group.ID,
		&group.SenderID,
		&group.Name,
		&group.CreatedAt,
	)
	if err != nil {
		if isForeignKeyViolation(err) {
			return Group{}, fmt.Errorf("createGroup: %w", errForeignKey)
		}
		return Group{}, fmt.Errorf("createGroup: %w", err)
	}

	return group, nil
}

func (repo *PGXRepository) listGroup(ctx context.Context) ([]Group, error) {
	const query = `
		SELECT id, sender_id, name, created_at
		FROM contact_groups
		ORDER BY name ASC`

	rows, err := repo.db.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("listGroup: %w", err)
	}
	defer rows.Close()

	groups := make([]Group, 0)
	for rows.Next() {
		var group Group
		err = rows.Scan(
			&group.ID,
			&group.SenderID,
			&group.Name,
			&group.CreatedAt,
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

func (repo *PGXRepository) findGroup(ctx context.Context, id uuid.UUID) (Group, error) {
	const query = `
		SELECT id, sender_id, name, created_at
		FROM contact_groups
		WHERE id = $1`

	var group Group
	err := repo.db.QueryRow(ctx,
		query,
		id, //$1
	).Scan(
		&group.ID,
		&group.SenderID,
		&group.Name,
		&group.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Group{}, fmt.Errorf("findGroup: %w", errNotFound)
		}
		return Group{}, fmt.Errorf("findGroup: %w", err)
	}

	return group, nil
}

func (repo *PGXRepository) deleteGroup(ctx context.Context, id uuid.UUID) error {
	const query = `
		DELETE FROM contact_groups
		WHERE id = $1`

	ct, err := repo.db.Exec(ctx,
		query,
		id, //$1
	)
	if err != nil {
		return fmt.Errorf("deleteGroup: %w", err)
	}

	if ct.RowsAffected() == 0 {
		return fmt.Errorf("deleteGroup: %w", errNotFound)
	}

	return nil
}

func (repo *PGXRepository) updateGroup(ctx context.Context, id uuid.UUID, req UpdateGroupRequest) (Group, error) {
	const query = `
		UPDATE contact_groups
		SET name = $2
		WHERE id = $1
		RETURNING id, sender_id, name, created_at`

	var group Group
	err := repo.db.QueryRow(ctx,
		query,
		id,       //$1
		req.Name, //$2
	).Scan(
		&group.ID,
		&group.SenderID,
		&group.Name,
		&group.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Group{}, fmt.Errorf("updateGroup: %w", errNotFound)
		}
		return Group{}, fmt.Errorf("updateGroup: %w", err)
	}

	return group, nil
}

func (repo *PGXRepository) addContact(ctx context.Context, groupID, contactID uuid.UUID) error {
	const query = `
		INSERT INTO contact_group_members (group_id, contact_id)
		VALUES ($1, $2)
		ON CONFLICT DO NOTHING`

	ct, err := repo.db.Exec(ctx,
		query,
		groupID,   //$1
		contactID, //$2
	)
	if err != nil {
		if isForeignKeyViolation(err) {
			return fmt.Errorf("addContact: %w", errForeignKey)
		}
		return fmt.Errorf("addContact: %w", err)
	}

	// ON CONFLICT DO NOTHING affects no rows when the membership already exists.
	// Adding an existing member is idempotent, so that is success.
	if ct.RowsAffected() == 0 {
		return nil
	}

	return nil
}

func (repo *PGXRepository) removeContact(ctx context.Context, groupID, contactID uuid.UUID) error {
	const query = `
		DELETE FROM contact_group_members
		WHERE group_id = $1 AND contact_id = $2`

	ct, err := repo.db.Exec(ctx,
		query,
		groupID,   //$1
		contactID, //$2
	)
	if err != nil {
		return fmt.Errorf("removeContact: %w", err)
	}

	if ct.RowsAffected() == 0 {
		return fmt.Errorf("removeContact: %w", errNotFound)
	}

	return nil
}

func (repo *PGXRepository) listContact(ctx context.Context, id uuid.UUID) ([]ContactDTO, error) {
	const query = `
		SELECT c.id, c.name, c.number
		FROM contacts c
		JOIN contact_group_members cgm ON c.id = cgm.contact_id
		WHERE cgm.group_id = $1
		ORDER BY c.name ASC`

	rows, err := repo.db.Query(ctx,
		query,
		id, //$1
	)
	if err != nil {
		return nil, fmt.Errorf("listContact: %w", err)
	}
	defer rows.Close()

	contacts := make([]ContactDTO, 0)
	for rows.Next() {
		var contact ContactDTO
		err = rows.Scan(
			&contact.ID,
			&contact.Name,
			&contact.Number)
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
