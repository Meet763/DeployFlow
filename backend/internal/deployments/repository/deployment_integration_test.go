package repository_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	repo "deployflow/backend/internal/deployments/repository"
	"deployflow/backend/internal/platform/config"
	"deployflow/backend/migrations"
)

func TestDeploymentJobsAndReleaseImmutability(t *testing.T) {
	_ = config.LoadDotEnv("../../../.env")
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL unavailable")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	var salt [8]byte
	_, _ = rand.Read(salt[:])
	schema := "deployment_" + hex.EncodeToString(salt[:])
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.RuntimeParams["search_path"] = schema
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrations.Apply(ctx, conn); err != nil {
		t.Fatal(err)
	}
	conn.Close(ctx)
	poolcfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	poolcfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, poolcfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	p := repo.Postgres{Pool: pool}
	var user, workspace, project, environment, server int64
	must := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := pool.QueryRow(ctx, `INSERT INTO identity_users(email,password_hash,status) VALUES('deploy@example.invalid','x','active') RETURNING id`).Scan(&user); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO workspaces(name) VALUES('deploy') RETURNING id`).Scan(&workspace); err != nil {
		t.Fatal(err)
	}
	must(`INSERT INTO workspace_members(workspace_id,user_id,role) VALUES($1,$2,'owner')`, workspace, user)
	if err := pool.QueryRow(ctx, `INSERT INTO projects(workspace_id,name) VALUES($1,'app') RETURNING id`, workspace).Scan(&project); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO environments(project_id,name) VALUES($1,'production') RETURNING id`, project).Scan(&environment); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO servers(workspace_id,name,status) VALUES($1,'node','active') RETURNING id`, workspace).Scan(&server); err != nil {
		t.Fatal(err)
	}
	must(`INSERT INTO github_project_repositories(project_id,github_repository_id,full_name,branch,is_private,status) VALUES($1,101,'owner/app','main',false,'active')`, project)
	release := func(run int64, digit string) int64 {
		t.Helper()
		b, err := p.RecordBuild(ctx, repo.Build{ProjectID: project, RepositoryID: 101, WorkflowID: 201, RunID: run, RunAttempt: 1, CommitSHA: digit + fmt.Sprintf("%039s", "0"), Branch: "main", ImageRepository: "ghcr.io/owner/app", ImageDigest: "sha256:" + digit + fmt.Sprintf("%063s", "0")})
		if err != nil {
			t.Fatal(err)
		}
		var id int64
		if err := pool.QueryRow(ctx, `SELECT id FROM releases WHERE build_id=$1`, b.ID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	first := release(301, "a")
	second := release(302, "b")
	submission, err := p.SubmitBuild(ctx, repo.Submission{Build: repo.Build{ProjectID: project, RepositoryID: 101, WorkflowID: 201, RunID: 303, RunAttempt: 1, CommitSHA: "c" + fmt.Sprintf("%039s", "0"), Branch: "main", ImageRepository: "ghcr.io/owner/app", ImageDigest: "sha256:c" + fmt.Sprintf("%063s", "0")}})
	if err != nil {
		t.Fatal(err)
	}
	must(`UPDATE github_project_repositories SET status='denied' WHERE project_id=$1`, project)
	if err := p.FinishBuild(ctx, submission, true); err != nil {
		t.Fatal(err)
	}
	var rejected string
	if err := pool.QueryRow(ctx, `SELECT status FROM build_submissions WHERE id=$1`, submission.ID).Scan(&rejected); err != nil || rejected != "rejected" {
		t.Fatalf("disconnected source release: %s %v", rejected, err)
	}
	must(`UPDATE github_project_repositories SET status='active' WHERE project_id=$1`, project)
	if _, err := pool.Exec(ctx, `UPDATE releases SET image_digest='changed' WHERE id=$1`, first); err == nil {
		t.Fatal("release mutated")
	}
	if _, err := p.Configure(ctx, user, workspace, project, environment, server, 8080, 18080, "/health"); err != nil {
		t.Fatal(err)
	}
	makeJob := func(id int64, key, operation string) repo.Job {
		t.Helper()
		j, err := p.Request(ctx, repo.RequestJob{UserID: user, WorkspaceID: workspace, ProjectID: project, EnvironmentID: environment, ReleaseID: id, IdempotencyKey: key, Operation: operation})
		if err != nil {
			t.Fatal(err)
		}
		return j
	}
	j := makeJob(first, "first-job", "deploy")
	duplicate := makeJob(first, "first-job", "deploy")
	if duplicate.ID != j.ID {
		t.Fatal("idempotency failed")
	}
	if _, err := p.Request(ctx, repo.RequestJob{UserID: user, WorkspaceID: workspace, ProjectID: project, EnvironmentID: environment, ReleaseID: second, IdempotencyKey: "second-job", Operation: "deploy"}); !errors.Is(err, repo.ErrConflict) {
		t.Fatalf("parallel operation %v", err)
	}
	claimed, err := p.Claim(ctx, server, "owner-one")
	if err != nil || claimed.ID != j.ID {
		t.Fatalf("claim %+v %v", claimed, err)
	}
	if _, err := p.Advance(ctx, repo.Report{ServerID: server, JobID: j.ID, Generation: j.Generation, LeaseOwner: "wrong", Status: "checking"}); !errors.Is(err, repo.ErrStale) {
		t.Fatalf("stale owner %v", err)
	}
	for _, status := range []string{"checking", "activating", "succeeded"} {
		if _, err := p.Advance(ctx, repo.Report{ServerID: server, JobID: j.ID, Generation: j.Generation, LeaseOwner: "owner-one", Status: status}); err != nil {
			t.Fatalf("%s: %v", status, err)
		}
	}
	secondJob := makeJob(second, "second-job", "deploy")
	claimed, err = p.Claim(ctx, server, "owner-two")
	if err != nil || claimed.ID != secondJob.ID {
		t.Fatalf("second claim %v", err)
	}
	must(`UPDATE deployment_jobs SET lease_until=now()-interval '1 second' WHERE id=$1`, claimed.ID)
	restarted := repo.Postgres{Pool: pool}
	claimed, err = restarted.Claim(ctx, server, "owner-three")
	if err != nil || claimed.ID != secondJob.ID || claimed.Attempts != 2 {
		t.Fatalf("reclaim %+v %v", claimed, err)
	}
	if _, err := restarted.Advance(ctx, repo.Report{ServerID: server, JobID: secondJob.ID, Generation: secondJob.Generation, LeaseOwner: "owner-two", Status: "activating"}); !errors.Is(err, repo.ErrStale) {
		t.Fatalf("old owner accepted %v", err)
	}
	for _, status := range []string{"checking", "activating", "succeeded"} {
		if _, err := restarted.Advance(ctx, repo.Report{ServerID: server, JobID: secondJob.ID, Generation: secondJob.Generation, LeaseOwner: "owner-three", Status: status}); err != nil {
			t.Fatalf("second %s: %v", status, err)
		}
	}
	rollback := makeJob(first, "rollback-job", "rollback")
	claimed, err = restarted.Claim(ctx, server, "owner-four")
	if err != nil || claimed.ID != rollback.ID {
		t.Fatal(err)
	}
	for _, status := range []string{"checking", "activating", "succeeded"} {
		if _, err := restarted.Advance(ctx, repo.Report{ServerID: server, JobID: rollback.ID, Generation: rollback.Generation, LeaseOwner: "owner-four", Status: status}); err != nil {
			t.Fatalf("rollback %s: %v", status, err)
		}
	}
	var live, previous int64
	if err := pool.QueryRow(ctx, `SELECT live_release_id,previous_release_id FROM environment_targets WHERE environment_id=$1`, environment).Scan(&live, &previous); err != nil || live != first || previous != second {
		t.Fatalf("rollback live %d previous %d err %v", live, previous, err)
	}
	failed := makeJob(second, "disconnect-job", "deploy")
	for attempt := 1; attempt <= 3; attempt++ {
		claimed, err := restarted.Claim(ctx, server, fmt.Sprintf("owner-%d", attempt))
		if err != nil || claimed.ID != failed.ID || claimed.Attempts != attempt {
			t.Fatalf("disconnect attempt %d %+v %v", attempt, claimed, err)
		}
		must(`UPDATE deployment_jobs SET lease_until=now()-interval '1 second' WHERE id=$1`, failed.ID)
	}
	if _, err := restarted.Claim(ctx, server, "owner-four"); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("exhausted job claimed: %v", err)
	}
	var status string
	if err := pool.QueryRow(ctx, `SELECT status FROM deployment_jobs WHERE id=$1`, failed.ID).Scan(&status); err != nil || status != "failed" {
		t.Fatalf("retry status %s %v", status, err)
	}
	if _, err := restarted.TargetForUser(ctx, user+1000, workspace, project, environment); !errors.Is(err, repo.ErrForbidden) {
		t.Fatalf("unauthorized target: %v", err)
	}
	if _, err := restarted.Events(ctx, user+1000, workspace, project, environment, failed.ID); !errors.Is(err, repo.ErrForbidden) {
		t.Fatalf("unauthorized events: %v", err)
	}
	unsafe := makeJob(second, "unsafe-failure", "deploy")
	claimed, err = restarted.Claim(ctx, server, "owner-secret")
	if err != nil || claimed.ID != unsafe.ID {
		t.Fatalf("claim unsafe fixture: %v", err)
	}
	if _, err := restarted.Advance(ctx, repo.Report{ServerID: server, JobID: unsafe.ID, Generation: unsafe.Generation, LeaseOwner: "owner-secret", Status: "failed", Failure: "token=private-value"}); err != nil {
		t.Fatal(err)
	}
	history, err := restarted.Jobs(ctx, user, workspace, project, environment)
	if err != nil || len(history) == 0 || history[0].Failure != "Deployment failed." {
		t.Fatalf("unsafe failure exposed: %+v %v", history, err)
	}
	events, err := restarted.Events(ctx, user, workspace, project, environment, unsafe.ID)
	if err != nil || len(events) == 0 {
		t.Fatalf("missing safe events: %+v %v", events, err)
	}
	for _, item := range events {
		if strings.Contains(item.Message, "private-value") {
			t.Fatal("secret exposed in event")
		}
	}
}
