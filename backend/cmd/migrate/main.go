package main

import (
	"context"
	"errors"
	"log"
	"os"

	"github.com/jackc/pgx/v5"
	"deployflow/backend/internal/platform/config"
	"deployflow/backend/migrations"
)

func run(ctx context.Context) error {
	if err := config.LoadDotEnv(".env"); err != nil {
		return errors.New("unable to read .env")
	}
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return errors.New("DATABASE_URL is required")
	}
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	return migrations.Apply(ctx, conn)
}

func main() {
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}
