package repository

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"time"
)

var ErrForbidden = errors.New("server access denied")
var ErrInvalidCode = errors.New("invalid or expired enrollment code")
var ErrInvalidCredential = errors.New("invalid server credential")

type Postgres struct{ Pool *pgxpool.Pool }

func (p Postgres) Role(ctx context.Context, userID, workspaceID int64) (string, error) {
	var role string
	err := p.Pool.QueryRow(ctx, "SELECT role FROM workspace_members WHERE workspace_id=$1 AND user_id=$2", workspaceID, userID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrForbidden
	}
	return role, err
}
func (p Postgres) Create(ctx context.Context, userID, workspaceID int64, name string, codeHash []byte) (Server, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return Server{}, err
	}
	defer tx.Rollback(context.Background())
	var role string
	err = tx.QueryRow(ctx, "SELECT role FROM workspace_members WHERE workspace_id=$1 AND user_id=$2 FOR SHARE", workspaceID, userID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) || role != "owner" && role != "admin" {
		return Server{}, ErrForbidden
	}
	if err != nil {
		return Server{}, err
	}
	var row Server
	row.WorkspaceID = workspaceID
	row.Name = name
	row.Status = "pending"
	err = tx.QueryRow(ctx, "INSERT INTO servers(workspace_id,name) VALUES($1,$2) RETURNING id", workspaceID, name).Scan(&row.ID)
	if err != nil {
		return Server{}, err
	}
	_, err = tx.Exec(ctx, "INSERT INTO server_enrollment_codes(server_id,code_hash,expires_at) VALUES($1,$2,now()+interval '15 minutes')", row.ID, codeHash)
	if err != nil {
		return Server{}, err
	}
	return row, tx.Commit(ctx)
}
func (p Postgres) IssueCode(ctx context.Context, userID, workspaceID, serverID int64, hash []byte) error {
	tag, err := p.Pool.Exec(ctx, `INSERT INTO server_enrollment_codes(server_id,code_hash,expires_at,used_at) SELECT s.id,$1,now()+interval '15 minutes',NULL FROM servers s JOIN workspace_members m ON m.workspace_id=s.workspace_id WHERE s.id=$2 AND s.workspace_id=$3 AND s.status='pending' AND m.user_id=$4 AND m.role IN ('owner','admin') ON CONFLICT(server_id) DO UPDATE SET code_hash=EXCLUDED.code_hash,expires_at=EXCLUDED.expires_at,used_at=NULL`, hash, serverID, workspaceID, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrForbidden
	}
	return nil
}
func (p Postgres) List(ctx context.Context, userID, workspaceID int64) ([]Server, error) {
	if _, err := p.Role(ctx, userID, workspaceID); err != nil {
		return nil, err
	}
	rows, err := p.Pool.Query(ctx, "SELECT id,workspace_id,name,status,last_seen_at,capabilities,credential_version FROM servers WHERE workspace_id=$1 ORDER BY id", workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Server{}
	for rows.Next() {
		var v Server
		if err := rows.Scan(&v.ID, &v.WorkspaceID, &v.Name, &v.Status, &v.LastSeenAt, &v.Capabilities, &v.CredentialVersion); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (p Postgres) Enroll(ctx context.Context, codeHash, credentialHash []byte) (EnrollResult, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return EnrollResult{}, err
	}
	defer tx.Rollback(context.Background())
	var result EnrollResult
	err = tx.QueryRow(ctx, `SELECT s.id,s.workspace_id FROM server_enrollment_codes c JOIN servers s ON s.id=c.server_id WHERE c.code_hash=$1 AND c.used_at IS NULL AND c.expires_at>now() AND s.status='pending' FOR UPDATE OF c,s`, codeHash).Scan(&result.ServerID, &result.WorkspaceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return EnrollResult{}, ErrInvalidCode
	}
	if err != nil {
		return EnrollResult{}, err
	}
	_, err = tx.Exec(ctx, "UPDATE server_enrollment_codes SET used_at=now() WHERE server_id=$1", result.ServerID)
	if err != nil {
		return EnrollResult{}, err
	}
	err = tx.QueryRow(ctx, "UPDATE servers SET credential_hash=$1,credential_version=credential_version+1,status='active' WHERE id=$2 RETURNING credential_version", credentialHash, result.ServerID).Scan(&result.CredentialVersion)
	if err != nil {
		return EnrollResult{}, err
	}
	return result, tx.Commit(ctx)
}
func (p Postgres) Authenticate(ctx context.Context, credentialHash []byte) (Server, error) {
	var v Server
	err := p.Pool.QueryRow(ctx, "SELECT id,workspace_id,name,status,last_seen_at,capabilities,credential_version FROM servers WHERE credential_hash=$1 AND status='active'", credentialHash).Scan(&v.ID, &v.WorkspaceID, &v.Name, &v.Status, &v.LastSeenAt, &v.Capabilities, &v.CredentialVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return Server{}, ErrInvalidCredential
	}
	return v, err
}
func (p Postgres) Heartbeat(ctx context.Context, serverID int64, credentialHash, capabilities []byte) error {
	tag, err := p.Pool.Exec(ctx, "UPDATE servers SET last_seen_at=now(),capabilities=$1 WHERE id=$2 AND credential_hash=$3 AND status='active'", capabilities, serverID, credentialHash)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrInvalidCredential
	}
	return nil
}
func (p Postgres) Rotate(ctx context.Context, serverID int64, oldHash, newHash []byte) (int64, error) {
	var version int64
	err := p.Pool.QueryRow(ctx, "UPDATE servers SET credential_hash=$1,credential_version=credential_version+1 WHERE id=$2 AND credential_hash=$3 AND status='active' RETURNING credential_version", newHash, serverID, oldHash).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrInvalidCredential
	}
	return version, err
}
func (p Postgres) Revoke(ctx context.Context, userID, workspaceID, serverID int64) error {
	tag, err := p.Pool.Exec(ctx, `UPDATE servers s SET status='revoked',credential_hash=NULL WHERE s.id=$1 AND s.workspace_id=$2 AND EXISTS(SELECT 1 FROM workspace_members m WHERE m.workspace_id=s.workspace_id AND m.user_id=$3 AND m.role IN ('owner','admin'))`, serverID, workspaceID, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrForbidden
	}
	return nil
}
func Online(last *time.Time, now time.Time) bool {
	return last != nil && now.Sub(*last) < 90*time.Second
}
