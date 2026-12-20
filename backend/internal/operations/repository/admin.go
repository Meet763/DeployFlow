package repository

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"time"
)

type PlatformUser struct {
	ID        int64     `json:"id"`
	Email     string    `json:"email"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}
type PlatformWorkspace struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	Members int    `json:"members"`
}
type PlatformHealth struct {
	QueuedOperations int64 `json:"queued_operations"`
	FailedOperations int64 `json:"failed_operations"`
	OfflineServers   int64 `json:"offline_servers"`
}

func (p Postgres) Operator(ctx context.Context, userID int64) error {
	var exists bool
	err := p.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM platform_operators WHERE user_id=$1)`, userID).Scan(&exists)
	if err != nil {
		return err
	}
	if !exists {
		return ErrForbidden
	}
	return nil
}
func (p Postgres) PlatformUsers(ctx context.Context, userID int64) ([]PlatformUser, error) {
	if err := p.Operator(ctx, userID); err != nil {
		return nil, err
	}
	rows, err := p.Pool.Query(ctx, `SELECT id,email,status,created_at FROM identity_users ORDER BY id DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []PlatformUser{}
	for rows.Next() {
		var v PlatformUser
		if err := rows.Scan(&v.ID, &v.Email, &v.Status, &v.CreatedAt); err != nil {
			return nil, err
		}
		result = append(result, v)
	}
	return result, rows.Err()
}
func (p Postgres) PlatformWorkspaces(ctx context.Context, userID int64) ([]PlatformWorkspace, error) {
	if err := p.Operator(ctx, userID); err != nil {
		return nil, err
	}
	rows, err := p.Pool.Query(ctx, `SELECT w.id,w.name,w.status,(SELECT count(*) FROM workspace_members m WHERE m.workspace_id=w.id) FROM workspaces w ORDER BY w.id DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []PlatformWorkspace{}
	for rows.Next() {
		var v PlatformWorkspace
		if err := rows.Scan(&v.ID, &v.Name, &v.Status, &v.Members); err != nil {
			return nil, err
		}
		result = append(result, v)
	}
	return result, rows.Err()
}
func (p Postgres) PlatformStatus(ctx context.Context, userID int64) (PlatformHealth, error) {
	if err := p.Operator(ctx, userID); err != nil {
		return PlatformHealth{}, err
	}
	var v PlatformHealth
	err := p.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM operation_jobs WHERE status IN ('queued','leased')),(SELECT count(*) FROM operation_jobs WHERE status='failed'),(SELECT count(*) FROM servers WHERE status='active' AND (last_seen_at IS NULL OR last_seen_at<now()-interval '90 seconds'))`).Scan(&v.QueuedOperations, &v.FailedOperations, &v.OfflineServers)
	return v, err
}
func (p Postgres) SetUserStatus(ctx context.Context, operatorID, targetID int64, status string) error {
	if status != "active" && status != "suspended" {
		return ErrInvalid
	}
	if operatorID == targetID && status == "suspended" {
		return ErrConflict
	}
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	var allowed bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM platform_operators WHERE user_id=$1)`, operatorID).Scan(&allowed)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrForbidden
	}
	tag, err := tx.Exec(ctx, `UPDATE identity_users SET status=$1 WHERE id=$2 AND status<>$1`, status, targetID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}
	if status == "suspended" {
		if _, err = tx.Exec(ctx, `DELETE FROM identity_sessions WHERE user_id=$1`, targetID); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO platform_audit(operator_id,action,target_type,target_id) VALUES($1,$2,'user',$3)`, operatorID, "user_"+status, targetID)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func (p Postgres) SetWorkspaceStatus(ctx context.Context, operatorID, workspaceID int64, status string) error {
	if status != "active" && status != "suspended" {
		return ErrInvalid
	}
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	var allowed bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM platform_operators WHERE user_id=$1)`, operatorID).Scan(&allowed)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrForbidden
	}
	tag, err := tx.Exec(ctx, `UPDATE workspaces SET status=$1 WHERE id=$2 AND status<>$1`, status, workspaceID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}
	_, err = tx.Exec(ctx, `INSERT INTO platform_audit(operator_id,action,target_type,target_id) VALUES($1,$2,'workspace',$3)`, operatorID, "workspace_"+status, workspaceID)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func (p Postgres) WorkspaceActive(ctx context.Context, workspaceID int64) (bool, error) {
	var active bool
	err := p.Pool.QueryRow(ctx, `SELECT status='active' FROM workspaces WHERE id=$1`, workspaceID).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return active, err
}
