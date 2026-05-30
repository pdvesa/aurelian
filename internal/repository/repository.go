// why does go ppl name things like this ITS DB
package repository

import (
	"aurelian/config"
	"aurelian/internal/logging"
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

func NewPGXPool(cfg config.Config, log logging.Logger) (*pgxpool.Pool, error) {
	databaseURL := fmt.Sprintf(
		"postgres://%s:%s@%s:%d/%s?sslmode=disable",
		cfg.DB.User,
		cfg.DB.Password,
		cfg.DB.Address,
		cfg.DB.Port,
		cfg.DB.Name,
	)
	log.Debug(databaseURL)

	/*pgxCfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		log.Error("db config parse", "err", err)
		os.Exit(1)
	}*/
	//can be used to set up more options to db driver, parse from envs maybe
	//moe db setup functions to own file later

	// THERE IS PROBLEM WITH THIS LAUNCH THAT DB WONT TIMEOUT REQS AND CLIENT CONNECTION WILL EVENTUALLY BE TERMINATED BY HTTP
	db, err := pgxpool.New(context.Background(), databaseURL)
	if err != nil {
		log.Error("unable to create db connection pool", "err", err)
		return nil, fmt.Errorf("pgxpool.New: %w", err)
	}

	err = db.Ping(context.Background())
	if err != nil {
		log.Error("unable to ping db", "err", err)
		// db.Close()
		return nil, fmt.Errorf("db.Ping: %w", err)
	} // retry whatever etc. i dont know which one is more idiomatic go, just send error up or have slightly different msg here

	return db, nil
}
