package group

import (
	"aurelian/internal/logging"
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// this is dependent on callers definition of request which is eh but in this case not world ending
type repository interface {
	createGroup(ctx context.Context, req CreateGroupRequest) (Group, error)
	listGroup(ctx context.Context) ([]Group, error)
	findGroup(ctx context.Context, id uuid.UUID) (Group, error)
	deleteGroup(ctx context.Context, id uuid.UUID) error
	updateGroup(ctx context.Context, id uuid.UUID, req UpdateGroupRequest) (Group, error)
}

type PGXRepository struct {
	db  *pgxpool.Pool
	log logging.Logger
}

type Group struct {
	ID        uuid.UUID `json:"id"`
	SenderID  uuid.UUID `json:"sender_id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
} // example, i dont know if these db structs should be somewhere else, i will need alot structs for gazillino requests

func NewPGXRepository(db *pgxpool.Pool, log logging.Logger) repository {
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
		return nil, err
	}
	defer rows.Close()

	var groups []Group
	for rows.Next() {
		var group Group
		err := rows.Scan(
			&group.ID,
			&group.SenderID,
			&group.Name,
			&group.CreatedAt,
		)
		if err != nil {
			return nil, err
		}
		groups = append(groups, group)
	}

	err = rows.Err()
	if err != nil {
		return nil, err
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
		return Group{}, err
	}

	return group, nil
}

func (repo *PGXRepository) deleteGroup(ctx context.Context, id uuid.UUID) error {
	const query = `
		DELETE FROM contact_groups
		WHERE id = $1`

	ct, err := repo.db.Exec(ctx,
		query,
		id)
	if err != nil {
		return err
	}

	if ct.RowsAffected() == 0 {
		return pgx.ErrNoRows // could fmt.error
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
		return Group{}, err
	}

	return group, nil
}
