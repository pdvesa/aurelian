package group

import (
	"aurelian/internal/logging"
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type repository interface {
	createGroup(ctx context.Context, req CreateGroupRequest) (Group, error)
	listGroup(ctx context.Context) ([]Group, error)
	findGroup(ctx context.Context, id uuid.UUID) (Group, error)
	deleteGroup(ctx context.Context, id uuid.UUID) error
	updateGroup(ctx context.Context, id uuid.UUID, req UpdateGroupRequest) (Group, error)
}

type PGXRepository struct {
	db     *pgxpool.Pool
	logger logging.Logger
}

type Group struct {
	ID        uuid.UUID
	SenderID  uuid.UUID
	Name      string
	CreatedAt time.Time
} // example, i dont know if these db structs should be somewhere else, i will need alot structs for gazillino requests

func NewPGXRepository(db *pgxpool.Pool, log logging.Logger) repository {
	if db == nil || log == nil {
		panic("no nils please")
	} // could use default logger if nil
	return &PGXRepository{
		db:     db,
		logger: log,
	}
}

func (repo *PGXRepository) createGroup(ctx context.Context, req CreateGroupRequest) (Group, error) {
	return Group{}, nil
}

func (repo *PGXRepository) listGroup(ctx context.Context) ([]Group, error) {
	return []Group{}, nil
}

func (repo *PGXRepository) findGroup(ctx context.Context, id uuid.UUID) (Group, error) {
	return Group{}, nil
}

func (repo *PGXRepository) deleteGroup(ctx context.Context, id uuid.UUID) error {
	return nil
}

func (repo *PGXRepository) updateGroup(ctx context.Context, id uuid.UUID, req UpdateGroupRequest) (Group, error) {
	return Group{}, nil
}
