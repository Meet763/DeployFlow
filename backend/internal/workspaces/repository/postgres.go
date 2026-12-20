package repository

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrForbidden = errors.New("workspace access denied")
var ErrUserMissing = errors.New("account not found")
var ErrOwnerProtected = errors.New("owner membership is protected")

type Postgres struct{ Pool *pgxpool.Pool }

func (p Postgres) List(ctx context.Context, userID int64) ([]Workspace, error) {
	rows, err := p.Pool.Query(ctx, `SELECT w.id,w.name,m.role FROM workspaces w
		JOIN workspace_members m ON m.workspace_id=w.id WHERE m.user_id=$1 ORDER BY w.id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Workspace{}
	for rows.Next() {
		var workspace Workspace
		if err := rows.Scan(&workspace.ID, &workspace.Name, &workspace.Role); err != nil {
			return nil, err
		}
		result = append(result, workspace)
	}
	return result, rows.Err()
}

func (p Postgres) Create(ctx context.Context, userID int64, name string) (Workspace, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return Workspace{}, err
	}
	defer tx.Rollback(context.Background())
	workspace := Workspace{Name: name, Role: "owner"}
	err = tx.QueryRow(ctx, "INSERT INTO workspaces(name) VALUES($1) RETURNING id", name).Scan(&workspace.ID)
	if err != nil {
		return Workspace{}, err
	}
	_, err = tx.Exec(ctx, "INSERT INTO workspace_members(workspace_id,user_id,role) VALUES($1,$2,'owner')", workspace.ID, userID)
	if err != nil {
		return Workspace{}, err
	}
	return workspace, tx.Commit(ctx)
}

func (p Postgres) ListMembers(ctx context.Context, actorID, workspaceID int64) ([]Member, error) {
	var allowed bool
	err := p.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM workspace_members WHERE workspace_id=$1 AND user_id=$2)", workspaceID, actorID).Scan(&allowed)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, ErrForbidden
	}
	rows, err := p.Pool.Query(ctx, `SELECT u.id,u.email,m.role FROM workspace_members m
		JOIN identity_users u ON u.id=m.user_id WHERE m.workspace_id=$1 ORDER BY u.email`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Member{}
	for rows.Next() {
		var row Member
		if err := rows.Scan(&row.UserID, &row.Email, &row.Role); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

func (p Postgres) AddMember(ctx context.Context, actorID, workspaceID int64, email, role string) (Member, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return Member{}, err
	}
	defer tx.Rollback(context.Background())
	var actorRole string
	err = tx.QueryRow(ctx, "SELECT role FROM workspace_members WHERE workspace_id=$1 AND user_id=$2 FOR SHARE", workspaceID, actorID).Scan(&actorRole)
	if errors.Is(err, pgx.ErrNoRows) || actorRole != "owner" && actorRole != "admin" && err == nil {
		return Member{}, ErrForbidden
	}
	if err != nil {
		return Member{}, err
	}
	if actorRole == "admin" && role == "admin" {
		return Member{}, ErrForbidden
	}
	member := Member{Email: email, Role: role}
	err = tx.QueryRow(ctx, "SELECT id FROM identity_users WHERE email=$1 AND status='active'", email).Scan(&member.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Member{}, ErrUserMissing
	}
	if err != nil {
		return Member{}, err
	}
	_, err = tx.Exec(ctx, "INSERT INTO workspace_members(workspace_id,user_id,role) VALUES($1,$2,$3)", workspaceID, member.UserID, role)
	if err != nil {
		return Member{}, err
	}
	return member, tx.Commit(ctx)
}

func (p Postgres) RemoveMember(ctx context.Context, actorID, workspaceID, targetID int64) error {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	var role string
	err = tx.QueryRow(ctx, "SELECT role FROM workspace_members WHERE workspace_id=$1 AND user_id=$2 FOR SHARE", workspaceID, actorID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) || role != "owner" && role != "admin" && err == nil {
		return ErrForbidden
	}
	if err != nil {
		return err
	}
	var targetRole string
	err = tx.QueryRow(ctx, "SELECT role FROM workspace_members WHERE workspace_id=$1 AND user_id=$2 FOR UPDATE", workspaceID, targetID).Scan(&targetRole)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUserMissing
	}
	if err != nil {
		return err
	}
	if targetRole == "owner" {
		return ErrOwnerProtected
	}
	if role == "admin" && targetRole == "admin" {
		return ErrForbidden
	}
	_, err = tx.Exec(ctx, "DELETE FROM workspace_members WHERE workspace_id=$1 AND user_id=$2", workspaceID, targetID)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
