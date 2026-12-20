package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"
	"deployflow/backend/internal/platform/config"
)

func run(ctx context.Context, email string) error {
	if err := config.LoadDotEnv(".env"); err != nil {
		return err
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("DATABASE_URL is required")
	}
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return errors.New("operator email is required")
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	var id int64
	err = conn.QueryRow(ctx, `SELECT id FROM identity_users WHERE email=$1 AND status='active'`, email).Scan(&id)
	if err != nil {
		return errors.New("active account not found")
	}
	_, err = conn.Exec(ctx, `INSERT INTO platform_operators(user_id) VALUES($1) ON CONFLICT DO NOTHING`, id)
	return err
}
func main() {
	email := flag.String("email", "", "existing active operator account email")
	flag.Parse()
	if err := run(context.Background(), *email); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("Platform operator granted.")
}
