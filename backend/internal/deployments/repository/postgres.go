package repository

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"strings"
)

var ErrForbidden = errors.New("deployment access denied")
var ErrConflict = errors.New("deployment conflict")
var ErrStale = errors.New("stale deployment lease")

type Postgres struct{ Pool *pgxpool.Pool }

func (p Postgres) ProjectAccess(ctx context.Context, userID, workspaceID, projectID int64) error {
	var allowed bool
	err := p.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM projects p JOIN workspace_members m ON m.workspace_id=p.workspace_id WHERE p.id=$1 AND p.workspace_id=$2 AND m.user_id=$3)`, projectID, workspaceID, userID).Scan(&allowed)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrForbidden
	}
	return nil
}
func (p Postgres) EnvironmentAccess(ctx context.Context, userID, workspaceID, projectID, environmentID int64) error {
	var allowed bool
	err := p.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM environments e JOIN projects p ON p.id=e.project_id JOIN workspace_members m ON m.workspace_id=p.workspace_id WHERE e.id=$1 AND p.id=$2 AND p.workspace_id=$3 AND m.user_id=$4)`, environmentID, projectID, workspaceID, userID).Scan(&allowed)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrForbidden
	}
	return nil
}
func (p Postgres) TargetForUser(ctx context.Context, userID, workspaceID, projectID, environmentID int64) (*Target, error) {
	if err := p.EnvironmentAccess(ctx, userID, workspaceID, projectID, environmentID); err != nil {
		return nil, err
	}
	var v Target
	err := p.Pool.QueryRow(ctx, `SELECT environment_id,server_id,container_port,traffic_port,health_path,generation,live_release_id,previous_release_id FROM environment_targets WHERE environment_id=$1`, environmentID).Scan(&v.EnvironmentID, &v.ServerID, &v.ContainerPort, &v.TrafficPort, &v.HealthPath, &v.Generation, &v.LiveReleaseID, &v.PreviousReleaseID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	v.ProjectID = projectID
	return &v, err
}
func (p Postgres) SubmissionStatus(ctx context.Context, userID, workspaceID, projectID, submissionID int64) (SubmissionView, error) {
	var v SubmissionView
	err := p.Pool.QueryRow(ctx, `SELECT s.id,s.status,s.failure,r.id FROM build_submissions s JOIN projects p ON p.id=s.project_id JOIN workspace_members m ON m.workspace_id=p.workspace_id LEFT JOIN verified_builds b ON b.project_id=s.project_id AND b.run_id=s.run_id AND b.run_attempt=s.run_attempt LEFT JOIN releases r ON r.build_id=b.id WHERE s.id=$1 AND p.id=$2 AND p.workspace_id=$3 AND m.user_id=$4`, submissionID, projectID, workspaceID, userID).Scan(&v.ID, &v.Status, &v.Failure, &v.ReleaseID)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, ErrForbidden
	}
	return v, err
}

func (p Postgres) Releases(ctx context.Context, userID, workspaceID, projectID int64) ([]ReleaseView, error) {
	rows, err := p.Pool.Query(ctx, `SELECT r.id,r.commit_sha,r.image_repository,r.image_digest,b.run_id,r.created_at FROM releases r JOIN verified_builds b ON b.id=r.build_id JOIN projects p ON p.id=b.project_id JOIN workspace_members m ON m.workspace_id=p.workspace_id WHERE p.id=$1 AND p.workspace_id=$2 AND m.user_id=$3 ORDER BY r.id DESC LIMIT 100`, projectID, workspaceID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []ReleaseView{}
	for rows.Next() {
		var v ReleaseView
		if err := rows.Scan(&v.ID, &v.CommitSHA, &v.ImageRepository, &v.ImageDigest, &v.RunID, &v.CreatedAt); err != nil {
			return nil, err
		}
		result = append(result, v)
	}
	return result, rows.Err()
}
func (p Postgres) Jobs(ctx context.Context, userID, workspaceID, projectID, environmentID int64) ([]JobView, error) {
	if err := p.EnvironmentAccess(ctx, userID, workspaceID, projectID, environmentID); err != nil {
		return nil, err
	}
	rows, err := p.Pool.Query(ctx, `SELECT j.id,j.release_id,j.operation,j.status,j.generation,COALESCE(j.failure,''),j.created_at FROM deployment_jobs j JOIN environments e ON e.id=j.environment_id JOIN projects p ON p.id=e.project_id JOIN workspace_members m ON m.workspace_id=p.workspace_id WHERE j.environment_id=$1 AND p.id=$2 AND p.workspace_id=$3 AND m.user_id=$4 ORDER BY j.id DESC LIMIT 100`, environmentID, projectID, workspaceID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []JobView{}
	for rows.Next() {
		var v JobView
		if err := rows.Scan(&v.ID, &v.ReleaseID, &v.Operation, &v.Status, &v.Generation, &v.Failure, &v.CreatedAt); err != nil {
			return nil, err
		}
		v.Failure = safeFailure(v.Failure)
		result = append(result, v)
	}
	return result, rows.Err()
}
func safeFailure(raw string) string {
	switch raw {
	case "":
		return ""
	case "Image pull failed.", "Candidate startup failed.", "Candidate health check failed.", "Traffic switch failed.", "Agent disconnected after retry limit.":
		return raw
	case "agent disconnected after retry limit":
		return "Agent disconnected after retry limit."
	default:
		return "Deployment failed."
	}
}
func (p Postgres) Events(ctx context.Context, userID, workspaceID, projectID, environmentID, jobID int64) ([]EventView, error) {
	if err := p.EnvironmentAccess(ctx, userID, workspaceID, projectID, environmentID); err != nil {
		return nil, err
	}
	rows, err := p.Pool.Query(ctx, `SELECT a.event,a.created_at FROM deployment_audit a JOIN deployment_jobs j ON j.id=a.job_id WHERE j.id=$1 AND j.environment_id=$2 ORDER BY a.id LIMIT 100`, jobID, environmentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []EventView{}
	for rows.Next() {
		var v EventView
		if err := rows.Scan(&v.Event, &v.CreatedAt); err != nil {
			return nil, err
		}
		switch v.Event {
		case "requested":
			v.Message = "Deployment requested."
		case "claimed":
			v.Message = "Agent accepted the job."
		case "checking":
			v.Message = "Candidate started; health check in progress."
		case "activating":
			v.Message = "Health check passed; switching traffic."
		case "succeeded":
			v.Message = "Release is live."
		case "failed":
			v.Message = "Deployment failed; check the failure summary."
		default:
			continue
		}
		result = append(result, v)
	}
	return result, rows.Err()
}

func (p Postgres) Targets(ctx context.Context, serverID int64) ([]ActiveTarget, error) {
	rows, err := p.Pool.Query(ctx, `SELECT t.environment_id,t.traffic_port,t.container_port,t.live_release_id,COALESCE(r.image_repository,''),COALESCE(r.image_digest,''),t.health_path FROM environment_targets t LEFT JOIN releases r ON r.id=t.live_release_id WHERE t.server_id=$1 ORDER BY t.environment_id`, serverID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []ActiveTarget{}
	for rows.Next() {
		var v ActiveTarget
		if err := rows.Scan(&v.EnvironmentID, &v.TrafficPort, &v.ContainerPort, &v.LiveReleaseID, &v.ImageRepository, &v.ImageDigest, &v.HealthPath); err != nil {
			return nil, err
		}
		result = append(result, v)
	}
	return result, rows.Err()
}

func (p Postgres) BuildSource(ctx context.Context, workspaceID, projectID int64) (Source, error) {
	var v Source
	var installation *int64
	err := p.Pool.QueryRow(ctx, `SELECT p.id,c.github_repository_id,c.installation_id,c.full_name,c.branch,c.status FROM projects p JOIN github_project_repositories c ON c.project_id=p.id WHERE p.id=$1 AND p.workspace_id=$2`, projectID, workspaceID).Scan(&v.ProjectID, &v.RepositoryID, &installation, &v.FullName, &v.Branch, &v.Status)
	if errors.Is(err, pgx.ErrNoRows) || v.Status != "active" {
		return v, ErrForbidden
	}
	if installation != nil {
		v.InstallationID = *installation
	}
	return v, err
}
func (p Postgres) SubmitBuild(ctx context.Context, e Submission) (Submission, error) {
	original := e
	err := p.Pool.QueryRow(ctx, `INSERT INTO build_submissions(project_id,repository_id,installation_id,workflow_id,run_id,run_attempt,commit_sha,branch,image_repository,image_digest) VALUES($1,$2,NULLIF($3,0),$4,$5,$6,$7,$8,$9,$10) ON CONFLICT(project_id,run_id,run_attempt) DO UPDATE SET project_id=EXCLUDED.project_id RETURNING id,status,repository_id,workflow_id,commit_sha,branch,image_repository,image_digest`, e.ProjectID, e.RepositoryID, e.InstallationID, e.WorkflowID, e.RunID, e.RunAttempt, e.CommitSHA, e.Branch, e.ImageRepository, e.ImageDigest).Scan(&e.ID, &e.Status, &e.RepositoryID, &e.WorkflowID, &e.CommitSHA, &e.Branch, &e.ImageRepository, &e.ImageDigest)
	if err == nil && (e.RepositoryID != original.RepositoryID || e.WorkflowID != original.WorkflowID || e.CommitSHA != original.CommitSHA || e.Branch != original.Branch || e.ImageRepository != original.ImageRepository || e.ImageDigest != original.ImageDigest) {
		return Submission{}, ErrConflict
	}
	return e, err
}
func (p Postgres) PendingBuilds(ctx context.Context) ([]Submission, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,project_id,repository_id,COALESCE(installation_id,0),workflow_id,run_id,run_attempt,commit_sha,branch,image_repository,image_digest,status FROM build_submissions WHERE status='pending' AND (checked_at IS NULL OR checked_at<now()-interval '20 seconds') ORDER BY id LIMIT 25`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []Submission
	for rows.Next() {
		var s Submission
		if err := rows.Scan(&s.ID, &s.ProjectID, &s.RepositoryID, &s.InstallationID, &s.WorkflowID, &s.RunID, &s.RunAttempt, &s.CommitSHA, &s.Branch, &s.ImageRepository, &s.ImageDigest, &s.Status); err != nil {
			return nil, err
		}
		result = append(result, s)
	}
	return result, rows.Err()
}
func (p Postgres) FinishBuild(ctx context.Context, s Submission, verified bool) error {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if verified {
		var active int
		err = tx.QueryRow(ctx, `SELECT 1 FROM github_project_repositories WHERE project_id=$1 AND github_repository_id=$2 AND lower(full_name)=$3 AND branch=$4 AND status='active' AND COALESCE(installation_id,0)=$5 FOR SHARE`, s.ProjectID, s.RepositoryID, strings.TrimPrefix(s.ImageRepository, "ghcr.io/"), s.Branch, s.InstallationID).Scan(&active)
		if errors.Is(err, pgx.ErrNoRows) {
			verified = false
		} else if err != nil {
			return err
		}
	}
	status := "rejected"
	failure := "workflow failed or evidence changed"
	if verified {
		status = "verified"
		failure = ""
	}
	command, err := tx.Exec(ctx, `UPDATE build_submissions SET status=$1,failure=$2,checked_at=now() WHERE id=$3 AND status='pending'`, status, failure, s.ID)
	if err != nil {
		return err
	}
	if command.RowsAffected() == 0 {
		return tx.Commit(ctx)
	}
	if verified {
		var id int64
		err = tx.QueryRow(ctx, `INSERT INTO verified_builds(project_id,repository_id,workflow_id,run_id,run_attempt,commit_sha,branch,image_repository,image_digest) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT(project_id,run_id,run_attempt) DO UPDATE SET project_id=EXCLUDED.project_id RETURNING id`, s.ProjectID, s.RepositoryID, s.WorkflowID, s.RunID, s.RunAttempt, s.CommitSHA, s.Branch, s.ImageRepository, s.ImageDigest).Scan(&id)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO releases(build_id,image_repository,image_digest,commit_sha) VALUES($1,$2,$3,$4) ON CONFLICT(build_id) DO NOTHING`, id, s.ImageRepository, s.ImageDigest, s.CommitSHA)
		if err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
func (p Postgres) TouchBuild(ctx context.Context, id int64) error {
	_, err := p.Pool.Exec(ctx, `UPDATE build_submissions SET checked_at=now() WHERE id=$1 AND status='pending'`, id)
	return err
}

func (p Postgres) Source(ctx context.Context, userID, workspaceID, projectID int64) (Source, error) {
	var v Source
	var installation *int64
	err := p.Pool.QueryRow(ctx, `SELECT p.id,c.github_repository_id,c.installation_id,c.full_name,c.branch,c.status FROM projects p JOIN workspace_members m ON m.workspace_id=p.workspace_id JOIN github_project_repositories c ON c.project_id=p.id WHERE p.id=$1 AND p.workspace_id=$2 AND m.user_id=$3`, projectID, workspaceID, userID).Scan(&v.ProjectID, &v.RepositoryID, &installation, &v.FullName, &v.Branch, &v.Status)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, ErrForbidden
	}
	if installation != nil {
		v.InstallationID = *installation
	}
	return v, err
}
func (p Postgres) RecordBuild(ctx context.Context, e Build) (Build, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return Build{}, err
	}
	defer tx.Rollback(context.Background())
	var valid bool
	if !strings.HasPrefix(e.ImageRepository, "ghcr.io/") {
		return Build{}, ErrForbidden
	}
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM github_project_repositories WHERE project_id=$1 AND github_repository_id=$2 AND lower(full_name)=$3 AND branch=$4 AND status='active')`, e.ProjectID, e.RepositoryID, strings.TrimPrefix(e.ImageRepository, "ghcr.io/"), e.Branch).Scan(&valid)
	if err != nil {
		return Build{}, err
	}
	if !valid {
		return Build{}, ErrForbidden
	}
	err = tx.QueryRow(ctx, `INSERT INTO verified_builds(project_id,repository_id,workflow_id,run_id,run_attempt,commit_sha,branch,image_repository,image_digest) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT(project_id,run_id,run_attempt) DO NOTHING RETURNING id`, e.ProjectID, e.RepositoryID, e.WorkflowID, e.RunID, e.RunAttempt, e.CommitSHA, e.Branch, e.ImageRepository, e.ImageDigest).Scan(&e.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		var stored Build
		err = tx.QueryRow(ctx, `SELECT id,project_id,repository_id,workflow_id,run_id,run_attempt,commit_sha,branch,image_repository,image_digest FROM verified_builds WHERE project_id=$1 AND run_id=$2 AND run_attempt=$3`, e.ProjectID, e.RunID, e.RunAttempt).Scan(&stored.ID, &stored.ProjectID, &stored.RepositoryID, &stored.WorkflowID, &stored.RunID, &stored.RunAttempt, &stored.CommitSHA, &stored.Branch, &stored.ImageRepository, &stored.ImageDigest)
		if err != nil {
			return Build{}, err
		}
		if stored.RepositoryID != e.RepositoryID || stored.WorkflowID != e.WorkflowID || stored.CommitSHA != e.CommitSHA || stored.Branch != e.Branch || stored.ImageRepository != e.ImageRepository || stored.ImageDigest != e.ImageDigest {
			return Build{}, ErrConflict
		}
		e = stored
	} else if err != nil {
		return Build{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO releases(build_id,image_repository,image_digest,commit_sha) VALUES($1,$2,$3,$4) ON CONFLICT(build_id) DO NOTHING`, e.ID, e.ImageRepository, e.ImageDigest, e.CommitSHA)
	if err != nil {
		return Build{}, err
	}
	return e, tx.Commit(ctx)
}
func (p Postgres) Configure(ctx context.Context, userID, workspaceID, projectID, environmentID, serverID int64, port, trafficPort int, path string) (Target, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return Target{}, err
	}
	defer tx.Rollback(context.Background())
	var role string
	err = tx.QueryRow(ctx, `SELECT m.role FROM environments e JOIN projects p ON p.id=e.project_id JOIN workspace_members m ON m.workspace_id=p.workspace_id JOIN servers s ON s.workspace_id=p.workspace_id AND s.id=$1 AND s.status='active' WHERE e.id=$2 AND p.id=$3 AND p.workspace_id=$4 AND m.user_id=$5`, serverID, environmentID, projectID, workspaceID, userID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) || role != "owner" && role != "admin" {
		return Target{}, ErrForbidden
	}
	if err != nil {
		return Target{}, err
	}
	var target Target
	err = tx.QueryRow(ctx, `INSERT INTO environment_targets(environment_id,server_id,container_port,traffic_port,health_path) VALUES($1,$2,$3,$4,$5) ON CONFLICT(environment_id) DO UPDATE SET server_id=EXCLUDED.server_id,container_port=EXCLUDED.container_port,traffic_port=EXCLUDED.traffic_port,health_path=EXCLUDED.health_path,updated_at=now() WHERE environment_targets.live_release_id IS NULL AND NOT EXISTS(SELECT 1 FROM deployment_jobs WHERE environment_id=$1 AND status IN ('queued','leased','checking','activating')) RETURNING environment_id,server_id,container_port,traffic_port,health_path,generation,live_release_id,previous_release_id`, environmentID, serverID, port, trafficPort, path).Scan(&target.EnvironmentID, &target.ServerID, &target.ContainerPort, &target.TrafficPort, &target.HealthPath, &target.Generation, &target.LiveReleaseID, &target.PreviousReleaseID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Target{}, ErrConflict
	}
	if err != nil {
		return Target{}, err
	}
	target.ProjectID = projectID
	return target, tx.Commit(ctx)
}
func (p Postgres) Request(ctx context.Context, v RequestJob) (Job, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return Job{}, err
	}
	defer tx.Rollback(context.Background())
	var role string
	var target Target
	err = tx.QueryRow(ctx, `SELECT m.role,t.server_id,t.generation,t.container_port,t.health_path,t.live_release_id,t.previous_release_id FROM environment_targets t JOIN servers s ON s.id=t.server_id AND s.status='active' JOIN environments e ON e.id=t.environment_id JOIN projects p ON p.id=e.project_id JOIN workspace_members m ON m.workspace_id=p.workspace_id WHERE t.environment_id=$1 AND p.id=$2 AND p.workspace_id=$3 AND m.user_id=$4 FOR UPDATE OF t`, v.EnvironmentID, v.ProjectID, v.WorkspaceID, v.UserID).Scan(&role, &target.ServerID, &target.Generation, &target.ContainerPort, &target.HealthPath, &target.LiveReleaseID, &target.PreviousReleaseID)
	if errors.Is(err, pgx.ErrNoRows) || role != "owner" && role != "admin" {
		return Job{}, ErrForbidden
	}
	if err != nil {
		return Job{}, err
	}
	var existing Job
	err = tx.QueryRow(ctx, `SELECT id,release_id,generation,status,operation FROM deployment_jobs WHERE environment_id=$1 AND idempotency_key=$2`, v.EnvironmentID, v.IdempotencyKey).Scan(&existing.ID, &existing.ReleaseID, &existing.Generation, &existing.Status, &existing.Operation)
	if err == nil {
		if existing.ReleaseID != v.ReleaseID || existing.Operation != v.Operation {
			return Job{}, ErrConflict
		}
		existing.EnvironmentID = v.EnvironmentID
		existing.ServerID = target.ServerID
		return existing, tx.Commit(ctx)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Job{}, err
	}
	var releaseProject int64
	err = tx.QueryRow(ctx, `SELECT b.project_id FROM releases r JOIN verified_builds b ON b.id=r.build_id WHERE r.id=$1`, v.ReleaseID).Scan(&releaseProject)
	if err != nil || releaseProject != v.ProjectID {
		return Job{}, ErrForbidden
	}
	if v.Operation == "rollback" && (target.PreviousReleaseID == nil || *target.PreviousReleaseID != v.ReleaseID) {
		return Job{}, ErrForbidden
	}
	var active bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM deployment_jobs WHERE environment_id=$1 AND status IN ('queued','leased','checking','activating'))`, v.EnvironmentID).Scan(&active)
	if err != nil {
		return Job{}, err
	}
	if active {
		return Job{}, ErrConflict
	}
	job := Job{EnvironmentID: v.EnvironmentID, ServerID: target.ServerID, ReleaseID: v.ReleaseID, Generation: target.Generation + 1, Operation: v.Operation, Status: "queued", IdempotencyKey: v.IdempotencyKey}
	err = tx.QueryRow(ctx, `INSERT INTO deployment_jobs(environment_id,server_id,release_id,generation,idempotency_key,operation) VALUES($1,$2,$3,$4,$5,$6) RETURNING id`, job.EnvironmentID, job.ServerID, job.ReleaseID, job.Generation, job.IdempotencyKey, job.Operation).Scan(&job.ID)
	if err != nil {
		return Job{}, err
	}
	_, err = tx.Exec(ctx, "UPDATE environment_targets SET generation=$1 WHERE environment_id=$2", job.Generation, v.EnvironmentID)
	if err != nil {
		return Job{}, err
	}
	_, err = tx.Exec(ctx, "INSERT INTO deployment_audit(job_id,actor_type,actor_id,event) VALUES($1,'user',$2,'requested')", job.ID, v.UserID)
	if err != nil {
		return Job{}, err
	}
	return job, tx.Commit(ctx)
}
func (p Postgres) Claim(ctx context.Context, serverID int64, owner string) (Job, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return Job{}, err
	}
	defer tx.Rollback(context.Background())
	_, err = tx.Exec(ctx, `WITH expired AS (UPDATE deployment_jobs SET status='failed',failure='agent disconnected after retry limit',lease_until=NULL,completed_at=now() WHERE server_id=$1 AND status IN ('leased','checking','activating') AND lease_until<now() AND attempts>=max_attempts RETURNING id) INSERT INTO deployment_audit(job_id,actor_type,event,detail) SELECT id,'system','failed','agent disconnected after retry limit' FROM expired`, serverID)
	if err != nil {
		return Job{}, err
	}
	var j Job
	err = tx.QueryRow(ctx, `SELECT j.id,j.environment_id,j.release_id,j.generation,j.operation,j.attempts,t.container_port,t.traffic_port,t.health_path,t.previous_release_id,r.image_repository,r.image_digest FROM deployment_jobs j JOIN environment_targets t ON t.environment_id=j.environment_id JOIN releases r ON r.id=j.release_id JOIN servers s ON s.id=j.server_id JOIN environments e ON e.id=j.environment_id JOIN projects p ON p.id=e.project_id JOIN workspaces w ON w.id=p.workspace_id AND w.status='active' WHERE j.server_id=$1 AND s.status='active' AND (j.status='queued' OR (j.status IN ('leased','checking','activating') AND j.lease_until<now())) AND j.attempts<j.max_attempts AND j.generation=t.generation ORDER BY j.id FOR UPDATE OF j SKIP LOCKED LIMIT 1`, serverID).Scan(&j.ID, &j.EnvironmentID, &j.ReleaseID, &j.Generation, &j.Operation, &j.Attempts, &j.ContainerPort, &j.TrafficPort, &j.HealthPath, &j.PreviousReleaseID, &j.ImageRepository, &j.ImageDigest)
	if errors.Is(err, pgx.ErrNoRows) {
		if commitErr := tx.Commit(ctx); commitErr != nil {
			return Job{}, commitErr
		}
		return Job{}, err
	}
	if err != nil {
		return Job{}, err
	}
	j.ServerID = serverID
	j.LeaseOwner = owner
	j.Attempts++
	j.Status = "leased"
	err = tx.QueryRow(ctx, `UPDATE deployment_jobs SET status='leased',lease_owner=$1,lease_until=now()+interval '2 minutes',attempts=attempts+1 WHERE id=$2 RETURNING lease_until`, owner, j.ID).Scan(&j.LeaseUntil)
	if err != nil {
		return Job{}, err
	}
	_, err = tx.Exec(ctx, "INSERT INTO deployment_audit(job_id,actor_type,actor_id,event) VALUES($1,'agent',$2,'claimed')", j.ID, serverID)
	if err != nil {
		return Job{}, err
	}
	return j, tx.Commit(ctx)
}
func (p Postgres) Advance(ctx context.Context, v Report) (Job, error) {
	if v.Status == "failed" {
		v.Failure = safeFailure(v.Failure)
		if v.Failure == "" {
			v.Failure = "Deployment failed."
		}
	}
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return Job{}, err
	}
	defer tx.Rollback(context.Background())
	var j Job
	err = tx.QueryRow(ctx, `SELECT j.id,j.environment_id,j.release_id,j.generation,j.status,t.live_release_id FROM deployment_jobs j JOIN environment_targets t ON t.environment_id=j.environment_id JOIN servers s ON s.id=j.server_id AND s.status='active' JOIN environments e ON e.id=j.environment_id JOIN projects p ON p.id=e.project_id JOIN workspaces w ON w.id=p.workspace_id AND w.status='active' WHERE j.id=$1 AND j.server_id=$2 AND j.generation=$3 AND j.lease_owner=$4 AND j.lease_until>now() AND j.generation=t.generation FOR UPDATE OF j,t`, v.JobID, v.ServerID, v.Generation, v.LeaseOwner).Scan(&j.ID, &j.EnvironmentID, &j.ReleaseID, &j.Generation, &j.Status, &j.PreviousReleaseID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, ErrStale
	}
	if err != nil {
		return Job{}, err
	}
	allowed := map[string]string{"checking": "leased", "activating": "checking", "succeeded": "activating", "failed": "leased,checking,activating", "renew": "leased,checking,activating"}
	if !stringsContains(allowed[v.Status], j.Status) {
		return Job{}, ErrStale
	}
	if v.Status == "renew" {
		_, err = tx.Exec(ctx, "UPDATE deployment_jobs SET lease_until=now()+interval '2 minutes' WHERE id=$1", j.ID)
	} else if v.Status == "succeeded" {
		_, err = tx.Exec(ctx, "UPDATE environment_targets SET previous_release_id=live_release_id,live_release_id=$1,updated_at=now() WHERE environment_id=$2", j.ReleaseID, j.EnvironmentID)
		if err == nil {
			_, err = tx.Exec(ctx, "UPDATE deployment_jobs SET status='succeeded',lease_until=NULL,completed_at=now() WHERE id=$1", j.ID)
		}
	} else if v.Status == "failed" {
		_, err = tx.Exec(ctx, "UPDATE deployment_jobs SET status='failed',failure=$1,lease_until=NULL,completed_at=now() WHERE id=$2", v.Failure, j.ID)
	} else {
		_, err = tx.Exec(ctx, "UPDATE deployment_jobs SET status=$1,lease_until=now()+interval '2 minutes' WHERE id=$2", v.Status, j.ID)
	}
	if err != nil {
		return Job{}, err
	}
	_, err = tx.Exec(ctx, "INSERT INTO deployment_audit(job_id,actor_type,actor_id,event,detail) VALUES($1,'agent',$2,$3,$4)", j.ID, v.ServerID, v.Status, v.Failure)
	if err != nil {
		return Job{}, err
	}
	j.Status = v.Status
	return j, tx.Commit(ctx)
}
func stringsContains(allowed, current string) bool {
	for _, v := range strings.Split(allowed, ",") {
		if v == current {
			return true
		}
	}
	return false
}
