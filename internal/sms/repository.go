package sms

import (
	"aurelian/internal/logging"

	"github.com/jackc/pgx/v5/pgxpool"
)

type repository interface {
	// db funcs
}

type PGXRepository struct {
	db  *pgxpool.Pool
	log logging.Logger
}

func NewPGXRepository(db *pgxpool.Pool, log logging.Logger) repository {
	if db == nil || log == nil {
		panic("no nils please")
	} // could use default logger if nil
	return &PGXRepository{
		db:  db,
		log: log,
	}
}
