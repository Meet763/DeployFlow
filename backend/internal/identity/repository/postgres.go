package repository

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Postgres struct{ Pool *pgxpool.Pool }

func (p Postgres) CreatePending(ctx context.Context, user PendingUser) error {
	_, err := p.Pool.Exec(ctx, `INSERT INTO identity_users (email, password_hash, status)
		VALUES ($1, $2, 'active') ON CONFLICT (email) DO NOTHING`, user.Email, user.PasswordHash)
	return err
}

func (p Postgres) FindCredentials(ctx context.Context, email string) (UserCredentials, error) {
	var user UserCredentials
	err := p.Pool.QueryRow(ctx, `SELECT id, email, password_hash, status FROM identity_users WHERE email = $1`, email).
		Scan(&user.ID, &user.Email, &user.PasswordHash, &user.Status)
	return user, err
}

func (p Postgres) CreateSession(ctx context.Context, userID int64, tokenHash []byte, expiresAt time.Time) error {
	_, err := p.Pool.Exec(ctx, `INSERT INTO identity_sessions (user_id, token_hash, expires_at) VALUES ($1, $2, $3)`, userID, tokenHash, expiresAt)
	return err
}

func (p Postgres) SessionUser(ctx context.Context, hash []byte) (UserCredentials, error) {
	var user UserCredentials
	err := p.Pool.QueryRow(ctx, `SELECT u.id,u.email,u.status
		FROM identity_sessions s JOIN identity_users u ON u.id=s.user_id
		WHERE s.token_hash=$1 AND s.expires_at>now() AND u.status='active'`, hash).
		Scan(&user.ID, &user.Email, &user.Status)
	return user, err
}

func (p Postgres) DeleteSession(ctx context.Context, hash []byte) error {
	_, err := p.Pool.Exec(ctx, "DELETE FROM identity_sessions WHERE token_hash=$1", hash)
	return err
}
