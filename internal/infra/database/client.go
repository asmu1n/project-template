package database

import (
	"context"
	"fmt"

	"projecttemp/ent"
	"projecttemp/internal/config"
	"projecttemp/internal/port"

	_ "github.com/lib/pq"
)

type DB interface {
	Migrate(context.Context) error
	Close() error
	Cli(context.Context) *ent.Client
	port.TxManager
}

type db struct {
	Client *ent.Client
}

func New(config *config.DatabaseConfig) (*db, error) {

	dsn := fmt.Sprintf("host=%s port=%d user=%s password=%s dbname=%s sslmode=disable",
		config.Host, config.Port, config.User, config.Password, config.DBName)

	client, err := ent.Open("postgres", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	return &db{Client: client}, nil
}

func (db *db) Migrate(ctx context.Context) error {
	return db.Client.Schema.Create(ctx)
}

func (db *db) Close() error {
	if db.Client != nil {
		return db.Client.Close()
	}
	return nil
}
