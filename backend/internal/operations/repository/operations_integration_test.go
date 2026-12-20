package repository_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	repo "deployflow/backend/internal/operations/repository"
	"deployflow/backend/internal/platform/config"
	"deployflow/backend/migrations"
)

func TestOperationPermissionsLeasesAndReports(t *testing.T) {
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
	schema := "operations_" + hex.EncodeToString(salt[:])
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.RuntimeParams["search_path"] = schema
	connection, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrations.Apply(ctx, connection); err != nil {
		t.Fatal(err)
	}
	connection.Close(ctx)
	poolCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	poolCfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	p := repo.Postgres{Pool: pool}
	var owner, member, outsider, workspace, otherWorkspace, project, environment, server int64
	insert := func(query string, args ...any) int64 {
		t.Helper()
		var id int64
		if err := pool.QueryRow(ctx, query, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	owner = insert(`INSERT INTO identity_users(email,password_hash,status) VALUES('ops-owner@example.invalid','x','active') RETURNING id`)
	member = insert(`INSERT INTO identity_users(email,password_hash,status) VALUES('ops-member@example.invalid','x','active') RETURNING id`)
	outsider = insert(`INSERT INTO identity_users(email,password_hash,status) VALUES('ops-outside@example.invalid','x','active') RETURNING id`)
	workspace = insert(`INSERT INTO workspaces(name) VALUES('operations') RETURNING id`)
	otherWorkspace = insert(`INSERT INTO workspaces(name) VALUES('other') RETURNING id`)
	exec(`INSERT INTO workspace_members(workspace_id,user_id,role) VALUES($1,$2,'owner'),($1,$3,'member'),($4,$5,'owner')`, workspace, owner, member, otherWorkspace, outsider)
	project = insert(`INSERT INTO projects(workspace_id,name) VALUES($1,'app') RETURNING id`, workspace)
	environment = insert(`INSERT INTO environments(project_id,name) VALUES($1,'staging') RETURNING id`, project)
	server = insert(`INSERT INTO servers(workspace_id,name,status) VALUES($1,'node','active') RETURNING id`, workspace)
	root, err := p.Register(ctx, owner, workspace, server, &environment, "Uploads", "UPLOADS", "file")
	if err != nil {
		t.Fatal(err)
	}
	database, err := p.Register(ctx, owner, workspace, server, &environment, "Main database", "MAIN", "database")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Resources(ctx, outsider, workspace, "file"); !errors.Is(err, repo.ErrForbidden) {
		t.Fatalf("outsider read %v", err)
	}
	if _, err := p.Register(ctx, member, workspace, server, nil, "Bad", "BAD", "file"); !errors.Is(err, repo.ErrForbidden) {
		t.Fatalf("member register %v", err)
	}
	if _, err := p.Request(ctx, repo.NewJob{WorkspaceID: workspace, UserID: member, ResourceID: root.ID, Kind: "file_trash", IdempotencyKey: "member-trash", Args: json.RawMessage(`{"path":"a","expected_version":"x"}`)}); !errors.Is(err, repo.ErrForbidden) {
		t.Fatalf("member trash %v", err)
	}
	listing, err := p.Request(ctx, repo.NewJob{WorkspaceID: workspace, UserID: member, ResourceID: root.ID, Kind: "file_list", IdempotencyKey: "list-root-1", Args: json.RawMessage(`{"path":""}`)})
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := p.Request(ctx, repo.NewJob{WorkspaceID: workspace, UserID: member, ResourceID: root.ID, Kind: "file_list", IdempotencyKey: "list-root-1", Args: json.RawMessage(`{"path":""}`)})
	if err != nil || duplicate.ID != listing.ID {
		t.Fatalf("idempotency %+v %v", duplicate, err)
	}
	if _, err := p.Request(ctx, repo.NewJob{WorkspaceID: workspace, UserID: member, ResourceID: root.ID, Kind: "file_stat", IdempotencyKey: "list-root-1", Args: json.RawMessage(`{"path":"a"}`)}); !errors.Is(err, repo.ErrConflict) {
		t.Fatalf("changed request %v", err)
	}
	claimed, err := p.Claim(ctx, server, "first-owner")
	if err != nil || claimed.ID != listing.ID {
		t.Fatalf("claim %+v %v", claimed, err)
	}
	if _, err := p.Report(ctx, repo.Report{ServerID: server, JobID: claimed.ID, LeaseOwner: "wrong", Status: "succeeded", Result: json.RawMessage(`{"entries":[]}`)}); !errors.Is(err, repo.ErrStale) {
		t.Fatalf("stale report %v", err)
	}
	if _, err := p.Report(ctx, repo.Report{ServerID: server, JobID: claimed.ID, LeaseOwner: "first-owner", Status: "succeeded", Result: json.RawMessage(`{"unexpected":"value"}`)}); !errors.Is(err, repo.ErrInvalid) {
		t.Fatalf("invalid result %v", err)
	}
	if _, err := p.Report(ctx, repo.Report{ServerID: server, JobID: claimed.ID, LeaseOwner: "first-owner", Status: "succeeded", Result: json.RawMessage(`{"entries":[]}`)}); err != nil {
		t.Fatal(err)
	}
	restarted := repo.Postgres{Pool: pool}
	stored, err := restarted.Job(ctx, member, workspace, listing.ID)
	if err != nil || stored.Status != "succeeded" {
		t.Fatalf("persisted job %+v %v", stored, err)
	}
	backup, err := p.Request(ctx, repo.NewJob{WorkspaceID: workspace, UserID: owner, ResourceID: database.ID, Kind: "backup", IdempotencyKey: "backup-001", Args: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	claimed, err = p.Claim(ctx, server, "backup-owner")
	if err != nil || claimed.ID != backup.ID {
		t.Fatalf("backup claim %+v %v", claimed, err)
	}
	exec(`UPDATE operation_jobs SET lease_until=now()-interval '1 second' WHERE id=$1`, backup.ID)
	claimed, err = restarted.Claim(ctx, server, "restart-owner")
	if err != nil || claimed.ID != backup.ID || claimed.Attempts != 2 {
		t.Fatalf("reclaim %+v %v", claimed, err)
	}
	if _, err := p.Report(ctx, repo.Report{ServerID: server, JobID: backup.ID, LeaseOwner: "backup-owner", Status: "failed", ErrorCode: "storage_failed"}); !errors.Is(err, repo.ErrStale) {
		t.Fatalf("old worker accepted %v", err)
	}
	result := json.RawMessage(`{"object_key":"` + strconv.FormatInt(workspace, 10) + `/` + strconv.FormatInt(backup.ID, 10) + `.dump","bytes":123,"sha256":"` + strings.Repeat("a", 64) + `"}`)
	if _, err := p.Report(ctx, repo.Report{ServerID: server, JobID: backup.ID, LeaseOwner: "restart-owner", Status: "succeeded", Result: result}); err != nil {
		t.Fatal(err)
	}
	restore, err := p.Request(ctx, repo.NewJob{WorkspaceID: workspace, UserID: owner, ResourceID: database.ID, Kind: "restore_test", IdempotencyKey: "restore-001", Args: json.RawMessage(`{"backup_job_id":` + strconv.FormatInt(backup.ID, 10) + `}`)})
	if err != nil {
		t.Fatal(err)
	}
	claimed, err = p.Claim(ctx, server, "restore-owner")
	if err != nil || claimed.ID != restore.ID || !strings.Contains(string(claimed.Args), "object_key") || !strings.Contains(string(claimed.Args), "sha256") {
		t.Fatalf("restore claim %+v %v", claimed, err)
	}
	if _, err := p.Report(ctx, repo.Report{ServerID: server, JobID: restore.ID, LeaseOwner: "restore-owner", Status: "failed", ErrorCode: "secret=bad"}); err != nil {
		t.Fatal(err)
	}
	stored, err = p.Job(ctx, owner, workspace, restore.ID)
	if err != nil || stored.ErrorCode != "operation_failed" {
		t.Fatalf("secret code %+v %v", stored, err)
	}
	settings, err := p.Settings(ctx, owner, workspace)
	if err != nil || settings.Version != 1 {
		t.Fatalf("settings %+v %v", settings, err)
	}
	if _, err := p.UpdateSettings(ctx, member, workspace, 1, 7, 30); !errors.Is(err, repo.ErrForbidden) {
		t.Fatalf("member settings %v", err)
	}
	settings, err = p.UpdateSettings(ctx, owner, workspace, 1, 7, 30)
	if err != nil || settings.Version != 2 {
		t.Fatalf("settings update %+v %v", settings, err)
	}
	if _, err := p.UpdateSettings(ctx, owner, workspace, 1, 7, 30); !errors.Is(err, repo.ErrConflict) {
		t.Fatalf("stale settings %v", err)
	}
	if _, err := p.AddCredential(ctx, member, workspace, "Main", "database", "MAIN"); !errors.Is(err, repo.ErrForbidden) {
		t.Fatalf("member credential %v", err)
	}
	credential, err := p.AddCredential(ctx, owner, workspace, "Main", "database", "MAIN")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.RevokeCredential(ctx, owner, workspace, credential.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Credentials(ctx, member, workspace); !errors.Is(err, repo.ErrForbidden) {
		t.Fatalf("member credential list %v", err)
	}
	if _, err := p.PlatformUsers(ctx, owner); !errors.Is(err, repo.ErrForbidden) {
		t.Fatalf("non-operator platform read %v", err)
	}
	exec(`INSERT INTO platform_operators(user_id) VALUES($1)`, owner)
	if _, err := p.PlatformUsers(ctx, owner); err != nil {
		t.Fatal(err)
	}
	if err := p.SetUserStatus(ctx, owner, owner, "suspended"); !errors.Is(err, repo.ErrConflict) {
		t.Fatalf("self suspension %v", err)
	}
	if err := p.SetUserStatus(ctx, owner, member, "suspended"); err != nil {
		t.Fatal(err)
	}
	var memberStatus string
	if err := pool.QueryRow(ctx, `SELECT status FROM identity_users WHERE id=$1`, member).Scan(&memberStatus); err != nil || memberStatus != "suspended" {
		t.Fatalf("member status %s %v", memberStatus, err)
	}
	if _, err := p.SetPolicy(ctx, owner, workspace, database.ID, 1, 7, true); err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE database_targets SET next_run_at=now()-interval '1 second' WHERE id=$1`, database.ID)
	if err := p.QueueDueBackups(ctx); err != nil {
		t.Fatal(err)
	}
	if err := p.QueueDueBackups(ctx); err != nil {
		t.Fatal(err)
	}
	var scheduled int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM operation_jobs WHERE database_target_id=$1 AND idempotency_key LIKE 'scheduled-%'`, database.ID).Scan(&scheduled); err != nil || scheduled != 1 {
		t.Fatalf("scheduled jobs %d %v", scheduled, err)
	}
	if err := p.SetWorkspaceStatus(ctx, owner, workspace, "suspended"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Claim(ctx, server, "after-suspension"); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("suspended workspace claim %v", err)
	}
	if err := p.SetWorkspaceStatus(ctx, owner, workspace, "active"); err != nil {
		t.Fatal(err)
	}
}
