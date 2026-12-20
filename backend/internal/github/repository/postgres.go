package repository

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"time"
)

var ErrForbidden = errors.New("workspace access denied")
var ErrConflict = errors.New("installation already bound to another workspace")

type Postgres struct{ Pool *pgxpool.Pool }

func (p Postgres) Role(ctx context.Context, userID, workspaceID int64) (string, error) {
	var role string
	err := p.Pool.QueryRow(ctx, "SELECT role FROM workspace_members WHERE user_id=$1 AND workspace_id=$2", userID, workspaceID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrForbidden
	}
	return role, err
}
func (p Postgres) ProjectRole(ctx context.Context, userID, workspaceID, projectID int64) (string, error) {
	var role string
	err := p.Pool.QueryRow(ctx, `SELECT m.role FROM projects p JOIN workspace_members m ON m.workspace_id=p.workspace_id WHERE p.id=$1 AND p.workspace_id=$2 AND m.user_id=$3`, projectID, workspaceID, userID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrForbidden
	}
	return role, err
}
func (p Postgres) StoreState(ctx context.Context, hash []byte, userID, workspaceID int64) error {
	_, err := p.Pool.Exec(ctx, "INSERT INTO github_setup_states(state_hash,workspace_id,user_id,expires_at) VALUES($1,$2,$3,now()+interval '15 minutes')", hash, workspaceID, userID)
	return err
}
func (p Postgres) ConsumeState(ctx context.Context, hash []byte, userID int64) (int64, error) {
	var workspaceID int64
	err := p.Pool.QueryRow(ctx, `UPDATE github_setup_states SET used_at=now() WHERE state_hash=$1 AND user_id=$2 AND used_at IS NULL AND expires_at>now() RETURNING workspace_id`, hash, userID).Scan(&workspaceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrForbidden
	}
	return workspaceID, err
}
func (p Postgres) BindInstallation(ctx context.Context, v BindInstallationParams) error {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	var role string
	err = tx.QueryRow(ctx, "SELECT role FROM workspace_members WHERE workspace_id=$1 AND user_id=$2 FOR SHARE", v.WorkspaceID, v.UserID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) || role != "owner" && role != "admin" {
		return ErrForbidden
	}
	if err != nil {
		return err
	}
	var existing int64
	err = tx.QueryRow(ctx, "SELECT workspace_id FROM github_installations WHERE installation_id=$1 FOR UPDATE", v.InstallationID).Scan(&existing)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err == nil && existing != v.WorkspaceID {
		return ErrConflict
	}
	tag, err := tx.Exec(ctx, `INSERT INTO github_installations(installation_id,workspace_id,account_login,account_id,status) VALUES($1,$2,$3,$4,'active') ON CONFLICT(installation_id) DO UPDATE SET account_login=EXCLUDED.account_login,account_id=EXCLUDED.account_id,status='active',updated_at=now() WHERE github_installations.workspace_id=EXCLUDED.workspace_id`, v.InstallationID, v.WorkspaceID, v.AccountLogin, v.AccountID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}
	if _, err = tx.Exec(ctx, "DELETE FROM github_installation_authorized_repositories WHERE installation_id=$1", v.InstallationID); err != nil {
		return err
	}
	for _, repoID := range v.RepositoryIDs {
		if repoID < 1 {
			return ErrForbidden
		}
		if _, err = tx.Exec(ctx, "INSERT INTO github_installation_authorized_repositories(installation_id,github_repository_id) VALUES($1,$2) ON CONFLICT DO NOTHING", v.InstallationID, repoID); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE github_project_repositories p SET status='denied',updated_at=now() WHERE p.installation_id=$1 AND NOT EXISTS(SELECT 1 FROM github_installation_authorized_repositories a WHERE a.installation_id=$1 AND a.github_repository_id=p.github_repository_id)`, v.InstallationID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func (p Postgres) AllowedRepositoryIDs(ctx context.Context, installationID int64) (map[int64]bool, error) {
	rows, err := p.Pool.Query(ctx, "SELECT github_repository_id FROM github_installation_authorized_repositories WHERE installation_id=$1", installationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		result[id] = true
	}
	return result, rows.Err()
}
func (p Postgres) Installations(ctx context.Context, userID, workspaceID int64) ([]Installation, error) {
	_, err := p.Role(ctx, userID, workspaceID)
	if err != nil {
		return nil, err
	}
	rows, err := p.Pool.Query(ctx, "SELECT installation_id,account_login,status FROM github_installations WHERE workspace_id=$1 ORDER BY account_login", workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Installation{}
	for rows.Next() {
		var item Installation
		if err := rows.Scan(&item.ID, &item.Account, &item.Status); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}
func (p Postgres) InstallationWorkspace(ctx context.Context, userID, workspaceID, installationID int64) (string, error) {
	_, err := p.Role(ctx, userID, workspaceID)
	if err != nil {
		return "", err
	}
	var status string
	err = p.Pool.QueryRow(ctx, "SELECT status FROM github_installations WHERE installation_id=$1 AND workspace_id=$2", installationID, workspaceID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrForbidden
	}
	return status, err
}
func (p Postgres) Connection(ctx context.Context, userID, workspaceID, projectID int64) (Connection, error) {
	_, err := p.ProjectRole(ctx, userID, workspaceID, projectID)
	if err != nil {
		return Connection{}, err
	}
	var item Connection
	err = p.Pool.QueryRow(ctx, "SELECT project_id,installation_id,github_repository_id,full_name,branch,is_private,status FROM github_project_repositories WHERE project_id=$1", projectID).Scan(&item.ProjectID, &item.InstallationID, &item.RepositoryID, &item.FullName, &item.Branch, &item.Private, &item.Status)
	return item, err
}
func (p Postgres) BindRepository(ctx context.Context, v BindParams) error {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	var role string
	err = tx.QueryRow(ctx, `SELECT m.role FROM projects p JOIN workspace_members m ON m.workspace_id=p.workspace_id WHERE p.id=$1 AND p.workspace_id=$2 AND m.user_id=$3 FOR SHARE OF m`, v.ProjectID, v.WorkspaceID, v.UserID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) || role != "owner" && role != "admin" {
		return ErrForbidden
	}
	if err != nil {
		return err
	}
	if v.InstallationID > 0 {
		var status string
		err = tx.QueryRow(ctx, "SELECT status FROM github_installations WHERE installation_id=$1 AND workspace_id=$2 FOR SHARE", v.InstallationID, v.WorkspaceID).Scan(&status)
		if errors.Is(err, pgx.ErrNoRows) || status != "active" {
			return ErrForbidden
		}
		if err != nil {
			return err
		}
		var allowed bool
		if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM github_installation_authorized_repositories WHERE installation_id=$1 AND github_repository_id=$2)", v.InstallationID, v.RepositoryID).Scan(&allowed); err != nil {
			return err
		}
		if !allowed {
			return ErrForbidden
		}
	}
	var installation any
	if v.InstallationID > 0 {
		installation = v.InstallationID
	}
	_, err = tx.Exec(ctx, `INSERT INTO github_project_repositories(project_id,installation_id,github_repository_id,full_name,branch,is_private) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(project_id) DO UPDATE SET installation_id=EXCLUDED.installation_id,github_repository_id=EXCLUDED.github_repository_id,full_name=EXCLUDED.full_name,branch=EXCLUDED.branch,is_private=EXCLUDED.is_private,status='active',updated_at=now()`, v.ProjectID, installation, v.RepositoryID, v.FullName, v.Branch, v.Private)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func (p Postgres) Disconnect(ctx context.Context, userID, workspaceID, projectID int64) error {
	role, err := p.ProjectRole(ctx, userID, workspaceID, projectID)
	if err != nil {
		return err
	}
	if role != "owner" && role != "admin" {
		return ErrForbidden
	}
	_, err = p.Pool.Exec(ctx, "DELETE FROM github_project_repositories WHERE project_id=$1", projectID)
	return err
}
func (p Postgres) RecordWebhook(ctx context.Context, v WebhookEvent) (bool, error) {
	tag, err := p.Pool.Exec(ctx, `INSERT INTO github_webhook_deliveries(delivery_id,event_name,action,installation_id,payload) VALUES($1,$2,$3,$4,$5) ON CONFLICT(delivery_id) DO NOTHING`, v.DeliveryID, v.EventName, v.Action, v.InstallationID, v.Payload)
	return tag.RowsAffected() == 1, err
}
func (p Postgres) ProcessWebhook(ctx context.Context, v WebhookEvent) error {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	var processedAt *time.Time
	if err := tx.QueryRow(ctx, "SELECT processed_at FROM github_webhook_deliveries WHERE delivery_id=$1 FOR UPDATE", v.DeliveryID).Scan(&processedAt); err != nil {
		return err
	}
	if processedAt != nil {
		return tx.Commit(ctx)
	}
	if v.InstallationID != nil {
		switch v.EventName {
		case "installation":
			if v.Action == "deleted" {
				_, err = tx.Exec(ctx, "UPDATE github_installations SET status='revoked',updated_at=now() WHERE installation_id=$1", *v.InstallationID)
			} else if v.Action == "suspend" {
				_, err = tx.Exec(ctx, "UPDATE github_installations SET status='suspended',updated_at=now() WHERE installation_id=$1", *v.InstallationID)
			} else if v.Action == "unsuspend" {
				_, err = tx.Exec(ctx, "UPDATE github_installations SET status='active',updated_at=now() WHERE installation_id=$1", *v.InstallationID)
			}
			if err == nil && v.Action == "unsuspend" {
				_, err = tx.Exec(ctx, "UPDATE github_project_repositories SET status='active',updated_at=now() WHERE installation_id=$1 AND status='denied'", *v.InstallationID)
			}
			if err == nil && v.Action == "deleted" {
				_, err = tx.Exec(ctx, "UPDATE github_project_repositories SET status='revoked',updated_at=now() WHERE installation_id=$1", *v.InstallationID)
			}
			if err == nil && v.Action == "suspend" {
				_, err = tx.Exec(ctx, "UPDATE github_project_repositories SET status='denied',updated_at=now() WHERE installation_id=$1", *v.InstallationID)
			}
		case "installation_repositories":
			if v.Action == "removed" {
				for _, repositoryID := range v.RepositoryIDs {
					_, err = tx.Exec(ctx, "UPDATE github_project_repositories SET status='denied',updated_at=now() WHERE installation_id=$1 AND github_repository_id=$2", *v.InstallationID, repositoryID)
					if err != nil {
						return err
					}
				}
			} else if v.Action == "added" {
				for _, repositoryID := range v.RepositoryIDs {
					_, err = tx.Exec(ctx, "UPDATE github_project_repositories SET status='active',updated_at=now() WHERE installation_id=$1 AND github_repository_id=$2 AND status='denied'", *v.InstallationID, repositoryID)
					if err != nil {
						return err
					}
				}
			}
		}
		if err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, "UPDATE github_webhook_deliveries SET processed_at=$2,processing_error=NULL WHERE delivery_id=$1", v.DeliveryID, time.Now())
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
