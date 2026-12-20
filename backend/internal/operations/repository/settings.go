package repository

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
)

func (p Postgres) Settings(ctx context.Context, userID, workspaceID int64) (Setting, error) {
	if _, err := p.Role(ctx, userID, workspaceID); err != nil {
		return Setting{}, err
	}
	_, err := p.Pool.Exec(ctx, `INSERT INTO workspace_settings(workspace_id) VALUES($1) ON CONFLICT DO NOTHING`, workspaceID)
	if err != nil {
		return Setting{}, err
	}
	var v Setting
	err = p.Pool.QueryRow(ctx, `SELECT workspace_id,version,trash_retention_days,backup_retention_days FROM workspace_settings WHERE workspace_id=$1`, workspaceID).Scan(&v.WorkspaceID, &v.Version, &v.TrashRetentionDays, &v.BackupRetentionDays)
	return v, err
}
func (p Postgres) UpdateSettings(ctx context.Context, userID, workspaceID, version int64, trashDays, backupDays int) (Setting, error) {
	role, err := p.Role(ctx, userID, workspaceID)
	if err != nil {
		return Setting{}, err
	}
	if !manager(role) {
		return Setting{}, ErrForbidden
	}
	if version < 1 || trashDays < 1 || trashDays > 90 || backupDays < 1 || backupDays > 365 {
		return Setting{}, ErrInvalid
	}
	var v Setting
	err = p.Pool.QueryRow(ctx, `UPDATE workspace_settings SET version=version+1,trash_retention_days=$1,backup_retention_days=$2,updated_at=now() WHERE workspace_id=$3 AND version=$4 RETURNING workspace_id,version,trash_retention_days,backup_retention_days`, trashDays, backupDays, workspaceID, version).Scan(&v.WorkspaceID, &v.Version, &v.TrashRetentionDays, &v.BackupRetentionDays)
	if errors.Is(err, pgx.ErrNoRows) {
		return Setting{}, ErrConflict
	}
	if err != nil {
		return Setting{}, err
	}
	_, err = p.Pool.Exec(ctx, `INSERT INTO workspace_audit(workspace_id,actor_type,actor_id,action,target_type,target_id,outcome) VALUES($1,'user',$2,'settings_updated','workspace',$1,'succeeded')`, workspaceID, userID)
	return v, err
}
func (p Postgres) Credentials(ctx context.Context, userID, workspaceID int64) ([]CredentialReference, error) {
	role, err := p.Role(ctx, userID, workspaceID)
	if err != nil {
		return nil, err
	}
	if !manager(role) {
		return nil, ErrForbidden
	}
	rows, err := p.Pool.Query(ctx, `SELECT id,name,purpose,agent_key,status FROM credential_references WHERE workspace_id=$1 ORDER BY id DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []CredentialReference{}
	for rows.Next() {
		var v CredentialReference
		if err := rows.Scan(&v.ID, &v.Name, &v.Purpose, &v.AgentKey, &v.Status); err != nil {
			return nil, err
		}
		result = append(result, v)
	}
	return result, rows.Err()
}
func (p Postgres) AddCredential(ctx context.Context, userID, workspaceID int64, name, purpose, key string) (CredentialReference, error) {
	role, err := p.Role(ctx, userID, workspaceID)
	if err != nil {
		return CredentialReference{}, err
	}
	if !manager(role) {
		return CredentialReference{}, ErrForbidden
	}
	var v CredentialReference
	err = p.Pool.QueryRow(ctx, `INSERT INTO credential_references(workspace_id,name,purpose,agent_key) VALUES($1,$2,$3,$4) RETURNING id,name,purpose,agent_key,status`, workspaceID, name, purpose, key).Scan(&v.ID, &v.Name, &v.Purpose, &v.AgentKey, &v.Status)
	if err != nil {
		return CredentialReference{}, err
	}
	_, err = p.Pool.Exec(ctx, `INSERT INTO workspace_audit(workspace_id,actor_type,actor_id,action,target_type,target_id,outcome) VALUES($1,'user',$2,'credential_reference_added','credential_reference',$3,'succeeded')`, workspaceID, userID, v.ID)
	return v, err
}
func (p Postgres) RevokeCredential(ctx context.Context, userID, workspaceID, credentialID int64) error {
	role, err := p.Role(ctx, userID, workspaceID)
	if err != nil {
		return err
	}
	if !manager(role) {
		return ErrForbidden
	}
	tag, err := p.Pool.Exec(ctx, `UPDATE credential_references SET status='revoked' WHERE id=$1 AND workspace_id=$2 AND status='active'`, credentialID, workspaceID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}
	_, err = p.Pool.Exec(ctx, `INSERT INTO workspace_audit(workspace_id,actor_type,actor_id,action,target_type,target_id,outcome) VALUES($1,'user',$2,'credential_reference_revoked','credential_reference',$3,'succeeded')`, workspaceID, userID, credentialID)
	return err
}
func (p Postgres) Audits(ctx context.Context, userID, workspaceID int64) ([]Audit, error) {
	role, err := p.Role(ctx, userID, workspaceID)
	if err != nil {
		return nil, err
	}
	if !manager(role) {
		return nil, ErrForbidden
	}
	rows, err := p.Pool.Query(ctx, `SELECT id,actor_type,action,target_type,target_id,outcome,created_at FROM workspace_audit WHERE workspace_id=$1 ORDER BY id DESC LIMIT 100`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Audit{}
	for rows.Next() {
		var v Audit
		if err := rows.Scan(&v.ID, &v.ActorType, &v.Action, &v.TargetType, &v.TargetID, &v.Outcome, &v.CreatedAt); err != nil {
			return nil, err
		}
		result = append(result, v)
	}
	return result, rows.Err()
}
