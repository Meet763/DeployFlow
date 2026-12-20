package repository

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrForbidden = errors.New("workspace access denied")

type Postgres struct{ Pool *pgxpool.Pool }

func (p Postgres) List(ctx context.Context, userID int64, workspaceID int64) ([]Project, error) {
	var allowed bool
	err := p.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM workspace_members WHERE workspace_id=$1 AND user_id=$2)", workspaceID, userID).Scan(&allowed)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, ErrForbidden
	}
	rows, err := p.Pool.Query(ctx, "SELECT id,workspace_id,name FROM projects WHERE workspace_id=$1 ORDER BY id", workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Project{}
	for rows.Next() {
		var row Project
		if err := rows.Scan(&row.ID, &row.WorkspaceID, &row.Name); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

func (p Postgres) Create(ctx context.Context, params CreateParams) (Project, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return Project{}, err
	}
	defer tx.Rollback(context.Background())
	var role string
	err = tx.QueryRow(ctx, "SELECT role FROM workspace_members WHERE workspace_id=$1 AND user_id=$2 FOR SHARE", params.WorkspaceID, params.UserID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return Project{}, ErrForbidden
	}
	if err != nil {
		return Project{}, err
	}
	if role != "owner" && role != "admin" {
		return Project{}, ErrForbidden
	}
	project := Project{WorkspaceID: params.WorkspaceID, Name: params.Name}
	err = tx.QueryRow(ctx, "INSERT INTO projects(workspace_id,name) VALUES($1,$2) RETURNING id", params.WorkspaceID, params.Name).Scan(&project.ID)
	if err != nil {
		return Project{}, err
	}
	_, err = tx.Exec(ctx, "INSERT INTO environments(project_id,name) VALUES($1,'staging')", project.ID)
	if err != nil {
		return Project{}, err
	}
	return project, tx.Commit(ctx)
}

func (p Postgres) ListEnvironments(ctx context.Context, userID, workspaceID, projectID int64) ([]Environment, error) {
	var allowed bool
	err := p.Pool.QueryRow(ctx, `SELECT EXISTS(
		SELECT 1 FROM projects p JOIN workspace_members m ON m.workspace_id=p.workspace_id
		WHERE p.id=$1 AND p.workspace_id=$2 AND m.user_id=$3
	)`, projectID, workspaceID, userID).Scan(&allowed)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, ErrForbidden
	}
	rows, err := p.Pool.Query(ctx, "SELECT id,name FROM environments WHERE project_id=$1 ORDER BY id", projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Environment{}
	for rows.Next() {
		var row Environment
		if err := rows.Scan(&row.ID, &row.Name); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

func (p Postgres) CreateEnvironment(ctx context.Context, params CreateParams, projectID int64) (Environment, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return Environment{}, err
	}
	defer tx.Rollback(context.Background())
	var role string
	err = tx.QueryRow(ctx, `SELECT m.role FROM projects p JOIN workspace_members m ON m.workspace_id=p.workspace_id
		WHERE p.id=$1 AND p.workspace_id=$2 AND m.user_id=$3 FOR SHARE OF m`,
		projectID, params.WorkspaceID, params.UserID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return Environment{}, ErrForbidden
	}
	if err != nil {
		return Environment{}, err
	}
	if role != "owner" && role != "admin" {
		return Environment{}, ErrForbidden
	}
	row := Environment{Name: params.Name}
	err = tx.QueryRow(ctx, "INSERT INTO environments(project_id,name) VALUES($1,$2) RETURNING id", projectID, params.Name).Scan(&row.ID)
	if err != nil {
		return Environment{}, err
	}
	return row, tx.Commit(ctx)
}

func (p Postgres) RenameProject(ctx context.Context, params CreateParams, projectID int64) (Project, error) {
	row := Project{ID: projectID, WorkspaceID: params.WorkspaceID, Name: params.Name}
	err := p.Pool.QueryRow(ctx, `UPDATE projects p SET name=$1
		WHERE p.id=$2 AND p.workspace_id=$3 AND EXISTS(
			SELECT 1 FROM workspace_members m WHERE m.workspace_id=p.workspace_id
			AND m.user_id=$4 AND m.role IN ('owner','admin'))
		RETURNING p.id`, params.Name, projectID, params.WorkspaceID, params.UserID).Scan(&row.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Project{}, ErrForbidden
	}
	return row, err
}

func (p Postgres) RenameEnvironment(ctx context.Context, params CreateParams, projectID, environmentID int64) (Environment, error) {
	row := Environment{ID: environmentID, Name: params.Name}
	err := p.Pool.QueryRow(ctx, `UPDATE environments e SET name=$1
		FROM projects p WHERE e.id=$2 AND e.project_id=p.id AND p.id=$3 AND p.workspace_id=$4
		AND EXISTS(SELECT 1 FROM workspace_members m WHERE m.workspace_id=p.workspace_id
			AND m.user_id=$5 AND m.role IN ('owner','admin'))
		RETURNING e.id`, params.Name, environmentID, projectID, params.WorkspaceID, params.UserID).Scan(&row.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Environment{}, ErrForbidden
	}
	return row, err
}
