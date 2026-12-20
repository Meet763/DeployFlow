package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrForbidden = errors.New("operation access denied")
var ErrConflict = errors.New("operation conflict")
var ErrStale = errors.New("operation lease expired")
var ErrInvalid = errors.New("invalid operation")

type Postgres struct{ Pool *pgxpool.Pool }

func (p Postgres) Role(ctx context.Context, userID, workspaceID int64) (string, error) {
	var role string
	err := p.Pool.QueryRow(ctx, `SELECT m.role FROM workspace_members m JOIN workspaces w ON w.id=m.workspace_id AND w.status='active' WHERE m.user_id=$1 AND m.workspace_id=$2`, userID, workspaceID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrForbidden
	}
	return role, err
}
func manager(role string) bool { return role == "owner" || role == "admin" }
func (p Postgres) Register(ctx context.Context, userID, workspaceID, serverID int64, environmentID *int64, name, alias, kind string) (Resource, error) {
	role, err := p.Role(ctx, userID, workspaceID)
	if err != nil {
		return Resource{}, err
	}
	if !manager(role) {
		return Resource{}, ErrForbidden
	}
	var valid bool
	err = p.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM servers s WHERE s.id=$1 AND s.workspace_id=$2 AND s.status='active' AND ($3::bigint IS NULL OR EXISTS(SELECT 1 FROM environments e JOIN projects p ON p.id=e.project_id WHERE e.id=$3 AND p.workspace_id=$2)))`, serverID, workspaceID, environmentID).Scan(&valid)
	if err != nil {
		return Resource{}, err
	}
	if !valid {
		return Resource{}, ErrForbidden
	}
	v := Resource{WorkspaceID: workspaceID, ServerID: serverID, EnvironmentID: environmentID, Name: name, Alias: alias}
	table := "file_roots"
	if kind == "database" {
		table = "database_targets"
	} else if kind != "file" {
		return Resource{}, ErrInvalid
	}
	err = p.Pool.QueryRow(ctx, fmt.Sprintf(`INSERT INTO %s(workspace_id,server_id,environment_id,name,alias) VALUES($1,$2,$3,$4,$5) RETURNING id`, table), workspaceID, serverID, environmentID, name, alias).Scan(&v.ID)
	if err != nil {
		return Resource{}, err
	}
	_, _ = p.Pool.Exec(ctx, `INSERT INTO workspace_audit(workspace_id,actor_type,actor_id,action,target_type,target_id,outcome) VALUES($1,'user',$2,'registered',$3,$4,'succeeded')`, workspaceID, userID, kind, v.ID)
	return v, nil
}
func (p Postgres) Resources(ctx context.Context, userID, workspaceID int64, kind string) ([]Resource, error) {
	if _, err := p.Role(ctx, userID, workspaceID); err != nil {
		return nil, err
	}
	table := "file_roots"
	cols := "id,workspace_id,server_id,environment_id,name,alias"
	if kind == "database" {
		table = "database_targets"
		cols += ",interval_hours,retention_days,enabled,next_run_at"
	} else if kind != "file" {
		return nil, ErrInvalid
	}
	rows, err := p.Pool.Query(ctx, fmt.Sprintf(`SELECT %s FROM %s WHERE workspace_id=$1 ORDER BY id`, cols, table), workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Resource{}
	for rows.Next() {
		var v Resource
		if kind == "database" {
			err = rows.Scan(&v.ID, &v.WorkspaceID, &v.ServerID, &v.EnvironmentID, &v.Name, &v.Alias, &v.IntervalHours, &v.RetentionDays, &v.Enabled, &v.NextRunAt)
		} else {
			err = rows.Scan(&v.ID, &v.WorkspaceID, &v.ServerID, &v.EnvironmentID, &v.Name, &v.Alias)
		}
		if err != nil {
			return nil, err
		}
		result = append(result, v)
	}
	return result, rows.Err()
}
func (p Postgres) SetPolicy(ctx context.Context, userID, workspaceID, targetID int64, intervalHours, retentionDays int, enabled bool) (Resource, error) {
	role, err := p.Role(ctx, userID, workspaceID)
	if err != nil {
		return Resource{}, err
	}
	if !manager(role) {
		return Resource{}, ErrForbidden
	}
	var v Resource
	err = p.Pool.QueryRow(ctx, `UPDATE database_targets SET interval_hours=$1,retention_days=$2,enabled=$3,next_run_at=now()+make_interval(hours=>$1) WHERE id=$4 AND workspace_id=$5 RETURNING id,workspace_id,server_id,environment_id,name,alias,interval_hours,retention_days,enabled,next_run_at`, intervalHours, retentionDays, enabled, targetID, workspaceID).Scan(&v.ID, &v.WorkspaceID, &v.ServerID, &v.EnvironmentID, &v.Name, &v.Alias, &v.IntervalHours, &v.RetentionDays, &v.Enabled, &v.NextRunAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Resource{}, ErrForbidden
	}
	return v, err
}
func (p Postgres) Request(ctx context.Context, v NewJob) (Job, error) {
	role, err := p.Role(ctx, v.UserID, v.WorkspaceID)
	if err != nil {
		return Job{}, err
	}
	if !manager(role) && v.Kind != "file_list" && v.Kind != "file_stat" {
		return Job{}, ErrForbidden
	}
	isFile := strings.HasPrefix(v.Kind, "file_")
	if !isFile && v.Kind != "backup" && v.Kind != "restore_test" {
		return Job{}, ErrInvalid
	}
	var serverID int64
	table := "file_roots"
	if !isFile {
		table = "database_targets"
	}
	err = p.Pool.QueryRow(ctx, fmt.Sprintf(`SELECT r.server_id FROM %s r JOIN servers s ON s.id=r.server_id AND s.status='active' WHERE r.id=$1 AND r.workspace_id=$2`, table), v.ResourceID, v.WorkspaceID).Scan(&serverID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, ErrForbidden
	}
	if err != nil {
		return Job{}, err
	}
	if v.Kind == "file_restore" {
		var priorID int64
		if err := json.Unmarshal(v.Args, &struct {
			TrashJobID *int64 `json:"trash_job_id"`
		}{TrashJobID: &priorID}); err != nil {
			return Job{}, ErrInvalid
		}
		var exists bool
		err = p.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM operation_jobs WHERE id=$1 AND workspace_id=$2 AND file_root_id=$3 AND kind='file_trash' AND status='succeeded' AND NOT EXISTS(SELECT 1 FROM operation_jobs r WHERE r.kind='file_restore' AND r.status='succeeded' AND (r.args->>'trash_job_id')::bigint=$1))`, priorID, v.WorkspaceID, v.ResourceID).Scan(&exists)
		if err != nil {
			return Job{}, err
		}
		if !exists {
			return Job{}, ErrConflict
		}
	}
	if v.Kind == "restore_test" {
		var priorID int64
		if err := json.Unmarshal(v.Args, &struct {
			BackupJobID *int64 `json:"backup_job_id"`
		}{BackupJobID: &priorID}); err != nil {
			return Job{}, ErrInvalid
		}
		var exists bool
		err = p.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM operation_jobs WHERE id=$1 AND workspace_id=$2 AND database_target_id=$3 AND kind='backup' AND status='succeeded')`, priorID, v.WorkspaceID, v.ResourceID).Scan(&exists)
		if err != nil {
			return Job{}, err
		}
		if !exists {
			return Job{}, ErrConflict
		}
	}
	j := Job{WorkspaceID: v.WorkspaceID, ServerID: serverID, Kind: v.Kind, Status: "queued", Args: v.Args}
	if isFile {
		j.FileRootID = &v.ResourceID
	} else {
		j.DatabaseTargetID = &v.ResourceID
	}
	err = p.Pool.QueryRow(ctx, `INSERT INTO operation_jobs(workspace_id,server_id,file_root_id,database_target_id,kind,args,requested_by,idempotency_key) VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT(workspace_id,idempotency_key) DO UPDATE SET idempotency_key=EXCLUDED.idempotency_key RETURNING id,kind,status,args,file_root_id,database_target_id,created_at`, v.WorkspaceID, serverID, j.FileRootID, j.DatabaseTargetID, v.Kind, v.Args, v.UserID, v.IdempotencyKey).Scan(&j.ID, &j.Kind, &j.Status, &j.Args, &j.FileRootID, &j.DatabaseTargetID, &j.CreatedAt)
	if err != nil {
		return Job{}, err
	}
	if j.Kind != v.Kind || !sameJSON(j.Args, v.Args) || isFile && (j.FileRootID == nil || *j.FileRootID != v.ResourceID) || !isFile && (j.DatabaseTargetID == nil || *j.DatabaseTargetID != v.ResourceID) {
		return Job{}, ErrConflict
	}
	_, _ = p.Pool.Exec(ctx, `INSERT INTO workspace_audit(workspace_id,actor_type,actor_id,action,target_type,target_id,outcome) VALUES($1,'user',$2,$3,'operation',$4,'queued')`, v.WorkspaceID, v.UserID, v.Kind, j.ID)
	return j, nil
}
func sameJSON(a, b json.RawMessage) bool {
	var left, right any
	if json.Unmarshal(a, &left) != nil || json.Unmarshal(b, &right) != nil {
		return false
	}
	return reflect.DeepEqual(left, right)
}
func (p Postgres) Jobs(ctx context.Context, userID, workspaceID int64) ([]Job, error) {
	if _, err := p.Role(ctx, userID, workspaceID); err != nil {
		return nil, err
	}
	rows, err := p.Pool.Query(ctx, `SELECT id,workspace_id,server_id,file_root_id,database_target_id,kind,status,args,result,COALESCE(error_code,''),attempts,created_at,completed_at FROM operation_jobs WHERE workspace_id=$1 ORDER BY id DESC LIMIT 100`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Job{}
	for rows.Next() {
		var v Job
		if err := rows.Scan(&v.ID, &v.WorkspaceID, &v.ServerID, &v.FileRootID, &v.DatabaseTargetID, &v.Kind, &v.Status, &v.Args, &v.Result, &v.ErrorCode, &v.Attempts, &v.CreatedAt, &v.CompletedAt); err != nil {
			return nil, err
		}
		result = append(result, v)
	}
	return result, rows.Err()
}
func (p Postgres) Job(ctx context.Context, userID, workspaceID, jobID int64) (Job, error) {
	if _, err := p.Role(ctx, userID, workspaceID); err != nil {
		return Job{}, err
	}
	var v Job
	err := p.Pool.QueryRow(ctx, `SELECT id,workspace_id,server_id,file_root_id,database_target_id,kind,status,args,result,COALESCE(error_code,''),attempts,created_at,completed_at FROM operation_jobs WHERE id=$1 AND workspace_id=$2`, jobID, workspaceID).Scan(&v.ID, &v.WorkspaceID, &v.ServerID, &v.FileRootID, &v.DatabaseTargetID, &v.Kind, &v.Status, &v.Args, &v.Result, &v.ErrorCode, &v.Attempts, &v.CreatedAt, &v.CompletedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, ErrForbidden
	}
	return v, err
}
func (p Postgres) Claim(ctx context.Context, serverID int64, owner string) (Job, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return Job{}, err
	}
	defer tx.Rollback(context.Background())
	_, err = tx.Exec(ctx, `UPDATE operation_jobs SET status='failed',error_code='agent_disconnected',lease_until=NULL,completed_at=now() WHERE server_id=$1 AND status='leased' AND lease_until<now() AND attempts>=max_attempts`, serverID)
	if err != nil {
		return Job{}, err
	}
	var j Job
	err = tx.QueryRow(ctx, `SELECT j.id,j.workspace_id,j.server_id,j.file_root_id,j.database_target_id,j.kind,j.args,COALESCE(f.alias,d.alias),j.attempts FROM operation_jobs j LEFT JOIN file_roots f ON f.id=j.file_root_id LEFT JOIN database_targets d ON d.id=j.database_target_id JOIN servers s ON s.id=j.server_id AND s.status='active' JOIN workspaces w ON w.id=j.workspace_id AND w.status='active' WHERE j.server_id=$1 AND (j.status='queued' OR (j.status='leased' AND j.lease_until<now())) AND j.attempts<j.max_attempts ORDER BY j.id FOR UPDATE OF j SKIP LOCKED LIMIT 1`, serverID).Scan(&j.ID, &j.WorkspaceID, &j.ServerID, &j.FileRootID, &j.DatabaseTargetID, &j.Kind, &j.Args, &j.Alias, &j.Attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		_ = tx.Commit(ctx)
		return Job{}, pgx.ErrNoRows
	}
	if err != nil {
		return Job{}, err
	}
	j.LeaseOwner = owner
	j.Status = "leased"
	j.Attempts++
	if j.Kind == "file_restore" || j.Kind == "restore_test" {
		var args map[string]any
		if err := json.Unmarshal(j.Args, &args); err != nil {
			return Job{}, err
		}
		key := "trash_job_id"
		column := "args->>'path'"
		if j.Kind == "restore_test" {
			key = "backup_job_id"
			column = "result->>'object_key'"
		}
		priorID, ok := args[key].(float64)
		if !ok || priorID < 1 {
			return Job{}, ErrInvalid
		}
		var value string
		var checksum string
		if j.Kind == "restore_test" {
			column += ",result->>'sha256'"
		} else {
			column += ",result->>'version'"
		}
		query := fmt.Sprintf(`SELECT %s FROM operation_jobs WHERE id=$1 AND workspace_id=$2 AND status='succeeded'`, column)
		var err error
		if j.Kind == "restore_test" {
			err = tx.QueryRow(ctx, query, int64(priorID), j.WorkspaceID).Scan(&value, &checksum)
		} else {
			err = tx.QueryRow(ctx, query, int64(priorID), j.WorkspaceID).Scan(&value, &checksum)
		}
		if err != nil {
			return Job{}, err
		}
		if j.Kind == "file_restore" {
			args["path"] = value
			args["expected_version"] = checksum
		} else {
			args["object_key"] = value
			args["sha256"] = checksum
		}
		j.Args, _ = json.Marshal(args)
	}
	_, err = tx.Exec(ctx, `UPDATE operation_jobs SET status='leased',lease_owner=$1,lease_until=now()+interval '5 minutes',attempts=attempts+1 WHERE id=$2`, owner, j.ID)
	if err != nil {
		return Job{}, err
	}
	return j, tx.Commit(ctx)
}
func safeCode(code string) string {
	switch code {
	case "path_denied", "version_changed", "not_found", "destination_exists", "backup_failed", "storage_failed", "restore_failed", "validation_failed", "configuration_missing", "agent_disconnected":
		return code
	default:
		return "operation_failed"
	}
}
func hex64(v string) bool {
	if len(v) != 64 {
		return false
	}
	for _, c := range v {
		if c < '0' || c > '9' && c < 'a' || c > 'f' {
			return false
		}
	}
	return true
}
func validResult(j Job, raw json.RawMessage) bool {
	if len(raw) == 0 || len(raw) > 16384 || !json.Valid(raw) {
		return false
	}
	switch j.Kind {
	case "file_list":
		var v struct {
			Entries []struct {
				Name string `json:"name"`
				Type string `json:"type"`
			} `json:"entries"`
		}
		if json.Unmarshal(raw, &v) != nil || v.Entries == nil || len(v.Entries) > 50 {
			return false
		}
		for _, e := range v.Entries {
			if e.Name == "" || strings.ContainsAny(e.Name, "/\\") || len(e.Name) > 255 {
				return false
			}
		}
		return true
	case "file_stat":
		var v struct {
			Version string `json:"version"`
			Size    int64  `json:"size"`
			Type    string `json:"type"`
		}
		return json.Unmarshal(raw, &v) == nil && hex64(v.Version) && v.Size >= 0 && v.Type == "file"
	case "file_trash":
		var v struct {
			TrashJobID int64  `json:"trash_job_id"`
			Version    string `json:"version"`
			Path       string `json:"path"`
		}
		return json.Unmarshal(raw, &v) == nil && v.TrashJobID == j.ID && hex64(v.Version) && v.Path != ""
	case "file_restore":
		var v struct {
			Restored bool `json:"restored"`
		}
		return json.Unmarshal(raw, &v) == nil && v.Restored
	case "backup":
		var v struct {
			ObjectKey string `json:"object_key"`
			Bytes     int64  `json:"bytes"`
			SHA256    string `json:"sha256"`
		}
		return json.Unmarshal(raw, &v) == nil && v.ObjectKey == fmt.Sprintf("%d/%d.dump", j.WorkspaceID, j.ID) && v.Bytes > 0 && hex64(v.SHA256)
	case "restore_test":
		var v struct {
			Validated   bool  `json:"validated"`
			BackupJobID int64 `json:"backup_job_id"`
		}
		return json.Unmarshal(raw, &v) == nil && v.Validated && v.BackupJobID > 0
	default:
		return false
	}
}
func (p Postgres) Report(ctx context.Context, v Report) (Job, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return Job{}, err
	}
	defer tx.Rollback(context.Background())
	var j Job
	err = tx.QueryRow(ctx, `SELECT j.id,j.workspace_id,j.server_id,j.kind,j.status,j.file_root_id,j.database_target_id FROM operation_jobs j JOIN servers s ON s.id=j.server_id AND s.status='active' JOIN workspaces w ON w.id=j.workspace_id AND w.status='active' WHERE j.id=$1 AND j.server_id=$2 AND j.lease_owner=$3 AND j.lease_until>now() AND j.status='leased' FOR UPDATE OF j`, v.JobID, v.ServerID, v.LeaseOwner).Scan(&j.ID, &j.WorkspaceID, &j.ServerID, &j.Kind, &j.Status, &j.FileRootID, &j.DatabaseTargetID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, ErrStale
	}
	if err != nil {
		return Job{}, err
	}
	if v.Status == "renew" {
		_, err = tx.Exec(ctx, `UPDATE operation_jobs SET lease_until=now()+interval '5 minutes' WHERE id=$1`, j.ID)
		if err != nil {
			return Job{}, err
		}
		return j, tx.Commit(ctx)
	}
	if v.Status != "succeeded" && v.Status != "failed" {
		return Job{}, ErrInvalid
	}
	if v.Status == "succeeded" && !validResult(j, v.Result) {
		return Job{}, ErrInvalid
	}
	if v.Status == "failed" {
		v.Result = nil
		v.ErrorCode = safeCode(v.ErrorCode)
	} else {
		v.ErrorCode = ""
	}
	_, err = tx.Exec(ctx, `UPDATE operation_jobs SET status=$1,result=$2,error_code=$3,lease_until=NULL,completed_at=now() WHERE id=$4`, v.Status, v.Result, v.ErrorCode, j.ID)
	if err != nil {
		return Job{}, err
	}
	targetType := "file_root"
	targetID := j.FileRootID
	if j.DatabaseTargetID != nil {
		targetType = "database_target"
		targetID = j.DatabaseTargetID
	}
	_, err = tx.Exec(ctx, `INSERT INTO workspace_audit(workspace_id,actor_type,actor_id,action,target_type,target_id,outcome) VALUES($1,'agent',$2,$3,$4,$5,$6)`, j.WorkspaceID, v.ServerID, j.Kind, targetType, targetID, v.Status)
	if err != nil {
		return Job{}, err
	}
	j.Status = v.Status
	j.Result = v.Result
	j.ErrorCode = v.ErrorCode
	j.CompletedAt = ptrTime(time.Now())
	return j, tx.Commit(ctx)
}
func ptrTime(v time.Time) *time.Time { return &v }
