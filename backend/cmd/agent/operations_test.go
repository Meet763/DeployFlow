package main

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"deployflow/backend/internal/platform/config"
)

func operation(id int64, kind string, args any) operationCommand {
	raw, _ := json.Marshal(args)
	return operationCommand{ID: id, WorkspaceID: 7, Kind: kind, Alias: "UPLOADS", Args: raw, LeaseOwner: strings.Repeat("a", 32)}
}
func TestFileOperationsContainmentAndRestore(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	t.Setenv("DEPLOYFLOW_FILE_ROOT_7_UPLOADS", root)
	if err := os.WriteFile(filepath.Join(root, "note.txt"), []byte("known file"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "escape.txt")); err == nil {
		if _, code, _ := fileOperation(operation(1, "file_stat", map[string]any{"path": "escape.txt"})); code == "" {
			t.Fatal("symlink escaped root")
		}
	}
	if _, code, _ := fileOperation(operation(1, "file_stat", map[string]any{"path": "../secret.txt"})); code != "path_denied" {
		t.Fatalf("traversal status %s", code)
	}
	listed, code, err := fileOperation(operation(1, "file_list", map[string]any{"path": ""}))
	if err != nil || code != "" {
		t.Fatalf("list %s %v", code, err)
	}
	if len(listed.(map[string]any)["entries"].([]fileEntry)) == 0 {
		t.Fatal("empty listing")
	}
	preview, code, err := fileOperation(operation(2, "file_stat", map[string]any{"path": "note.txt"}))
	if err != nil || code != "" {
		t.Fatalf("preview %s %v", code, err)
	}
	version := preview.(fileEntry).Version
	if preview.(fileEntry).Preview != "known file" {
		t.Fatalf("text preview %q", preview.(fileEntry).Preview)
	}
	if _, code, _ := fileOperation(operation(3, "file_trash", map[string]any{"path": "note.txt", "expected_version": strings.Repeat("0", 64)})); code != "version_changed" {
		t.Fatalf("stale version %s", code)
	}
	trashed, code, err := fileOperation(operation(4, "file_trash", map[string]any{"path": "note.txt", "expected_version": version}))
	if err != nil || code != "" {
		t.Fatalf("trash %s %v", code, err)
	}
	if trashed.(map[string]any)["trash_job_id"] != int64(4) {
		t.Fatal("wrong trash receipt")
	}
	if _, err := os.Stat(filepath.Join(root, "note.txt")); !os.IsNotExist(err) {
		t.Fatal("original still present")
	}
	if _, code, err := fileOperation(operation(4, "file_trash", map[string]any{"path": "note.txt", "expected_version": version})); err != nil || code != "" {
		t.Fatalf("retry trash %s %v", code, err)
	}
	if err := os.WriteFile(filepath.Join(root, "note.txt"), []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, code, _ := fileOperation(operation(5, "file_restore", map[string]any{"path": "note.txt", "trash_job_id": 4})); code != "destination_exists" {
		t.Fatalf("restore conflict %s", code)
	}
	if err := os.Remove(filepath.Join(root, "note.txt")); err != nil {
		t.Fatal(err)
	}
	if _, code, err := fileOperation(operation(5, "file_restore", map[string]any{"path": "note.txt", "trash_job_id": 4})); err != nil || code != "" {
		t.Fatalf("restore %s %v", code, err)
	}
	if _, code, err := fileOperation(operation(5, "file_restore", map[string]any{"path": "note.txt", "trash_job_id": 4, "expected_version": version})); err != nil || code != "" {
		t.Fatalf("replayed restore %s %v", code, err)
	}
	content, err := os.ReadFile(filepath.Join(root, "note.txt"))
	if err != nil || string(content) != "known file" {
		t.Fatalf("restored content %q %v", content, err)
	}
}
func TestBackupAndIsolatedRestore(t *testing.T) {
	_ = config.LoadDotEnv("../../.env")
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL unavailable")
	}
	dump := "C:/Program Files/PostgreSQL/18/bin/pg_dump.exe"
	restore := "C:/Program Files/PostgreSQL/18/bin/pg_restore.exe"
	if _, err := os.Stat(dump); err != nil {
		t.Skip("pg_dump unavailable")
	}
	if _, err := os.Stat(restore); err != nil {
		t.Skip("pg_restore unavailable")
	}
	t.Setenv("DEPLOYFLOW_PG_DUMP_PATH", dump)
	t.Setenv("DEPLOYFLOW_PG_RESTORE_PATH", restore)
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	adminCfg := cfg.Copy()
	adminCfg.Database = "postgres"
	admin, err := pgx.ConnectConfig(context.Background(), adminCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(context.Background())
	name := "deployflow_backup_fixture_" + strings.ToLower(strings.ReplaceAll(t.Name(), "/", "_"))
	if len(name) > 60 {
		name = name[:60]
	}
	if _, err := admin.Exec(context.Background(), "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)")
	targetCfg := cfg.Copy()
	targetCfg.Database = name
	db, err := pgx.ConnectConfig(context.Background(), targetCfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(context.Background(), "CREATE TABLE fixture_items(value text); INSERT INTO fixture_items VALUES('known-record')"); err != nil {
		t.Fatal(err)
	}
	db.Close(context.Background())
	targetURL := dsn
	parsed, err := url.Parse(targetURL)
	if err != nil {
		t.Fatal(err)
	}
	parsed.Path = "/" + name
	t.Setenv("DEPLOYFLOW_DATABASE_7_TEST_URL", parsed.String())
	adminURL, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	adminURL.Path = "/postgres"
	t.Setenv("DEPLOYFLOW_DATABASE_7_TEST_ADMIN_URL", adminURL.String())
	t.Setenv("DEPLOYFLOW_DATABASE_7_TEST_VALIDATION_SQL", "SELECT count(*) FROM fixture_items")
	root := t.TempDir()
	t.Setenv("DEPLOYFLOW_BACKUP_ROOT", root)
	backup := operation(21, "backup", map[string]any{})
	backup.Alias = "TEST"
	result, code, err := databaseOperation(context.Background(), backup)
	if err != nil || code != "" {
		t.Fatalf("backup %s %v", code, err)
	}
	record := result.(map[string]any)
	check := operation(22, "restore_test", map[string]any{"backup_job_id": 21, "object_key": record["object_key"], "sha256": record["sha256"]})
	check.Alias = "TEST"
	result, code, err = databaseOperation(context.Background(), check)
	if err != nil || code != "" || result.(map[string]any)["validation_result"] != "1" {
		t.Fatalf("restore test %s %v %+v", code, err, result)
	}
	blocked := filepath.Join(t.TempDir(), "blocked")
	if err := os.WriteFile(blocked, []byte("file"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DEPLOYFLOW_BACKUP_ROOT", blocked)
	failure := operation(23, "backup", map[string]any{})
	failure.Alias = "TEST"
	if _, code, _ := databaseOperation(context.Background(), failure); code != "storage_failed" {
		t.Fatalf("storage failure %s", code)
	}
}
