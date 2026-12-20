package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type operationCommand struct {
	ID          int64           `json:"id"`
	WorkspaceID int64           `json:"workspace_id"`
	Kind        string          `json:"kind"`
	Alias       string          `json:"alias"`
	Args        json.RawMessage `json:"args"`
	LeaseOwner  string          `json:"lease_owner"`
}
type fileEntry struct {
	Name       string    `json:"name"`
	Type       string    `json:"type"`
	Size       int64     `json:"size"`
	ModifiedAt time.Time `json:"modified_at"`
	Version    string    `json:"version,omitempty"`
	Preview    string    `json:"preview,omitempty"`
	Truncated  bool      `json:"truncated,omitempty"`
}

var aliasName = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,31}$`)

func safePath(v string, allowRoot bool) bool {
	if allowRoot && v == "" {
		return true
	}
	if v == "" || v == "." || strings.HasPrefix(v, "/") || strings.Contains(v, "\\") || strings.Contains(v, "\x00") || strings.Contains(v, ":") {
		return false
	}
	for _, part := range strings.Split(v, "/") {
		if part == "" || part == "." || part == ".." || part == ".deployflow-trash" {
			return false
		}
	}
	return true
}
func commandArgs(j operationCommand) (struct {
	Path            string `json:"path"`
	ExpectedVersion string `json:"expected_version"`
	TrashJobID      int64  `json:"trash_job_id"`
	BackupJobID     int64  `json:"backup_job_id"`
	ObjectKey       string `json:"object_key"`
	SHA256          string `json:"sha256"`
}, error) {
	var v struct {
		Path            string `json:"path"`
		ExpectedVersion string `json:"expected_version"`
		TrashJobID      int64  `json:"trash_job_id"`
		BackupJobID     int64  `json:"backup_job_id"`
		ObjectKey       string `json:"object_key"`
		SHA256          string `json:"sha256"`
	}
	err := json.Unmarshal(j.Args, &v)
	return v, err
}
func fileRoot(j operationCommand) (*os.Root, error) {
	if j.WorkspaceID < 1 || !aliasName.MatchString(j.Alias) {
		return nil, errors.New("invalid file root reference")
	}
	location := os.Getenv(fmt.Sprintf("DEPLOYFLOW_FILE_ROOT_%d_%s", j.WorkspaceID, j.Alias))
	if !filepath.IsAbs(location) {
		return nil, errors.New("file root is not configured")
	}
	return os.OpenRoot(location)
}
func fileVersion(root *os.Root, name string) (fileEntry, error) {
	var item fileEntry
	info, err := root.Lstat(name)
	if err != nil {
		return item, err
	}
	if !info.Mode().IsRegular() || info.Size() > 64<<20 {
		return item, errors.New("only regular files up to 64 MiB are supported")
	}
	file, err := root.Open(name)
	if err != nil {
		return item, err
	}
	defer file.Close()
	current, err := file.Stat()
	if err != nil {
		return item, err
	}
	if !current.Mode().IsRegular() || current.Size() != info.Size() || !current.ModTime().Equal(info.ModTime()) {
		return item, errors.New("file changed during preview")
	}
	hash := sha256.New()
	head, err := io.ReadAll(io.LimitReader(file, 4097))
	if err != nil {
		return item, err
	}
	_, _ = hash.Write(head)
	if _, err := io.Copy(hash, io.LimitReader(file, (64<<20)+1)); err != nil {
		return item, err
	}
	item = fileEntry{Name: path.Base(name), Type: "file", Size: current.Size(), ModifiedAt: current.ModTime().UTC(), Version: hex.EncodeToString(hash.Sum(nil))}
	preview := head
	if len(preview) > 4096 {
		preview = preview[:4096]
		item.Truncated = true
	}
	if utf8.Valid(preview) && !strings.ContainsRune(string(preview), '\x00') && strings.IndexFunc(string(preview), func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' }) < 0 {
		item.Preview = string(preview)
	}
	return item, nil
}
func fileOperation(j operationCommand) (any, string, error) {
	args, err := commandArgs(j)
	if err != nil {
		return nil, "path_denied", err
	}
	allowRoot := j.Kind == "file_list"
	if !safePath(args.Path, allowRoot) {
		return nil, "path_denied", errors.New("invalid relative path")
	}
	root, err := fileRoot(j)
	if err != nil {
		return nil, "configuration_missing", err
	}
	defer root.Close()
	switch j.Kind {
	case "file_list":
		name := args.Path
		if name == "" {
			name = "."
		}
		dir, err := root.Open(name)
		if err != nil {
			return nil, "path_denied", err
		}
		defer dir.Close()
		info, err := dir.Stat()
		if err != nil || !info.IsDir() {
			return nil, "path_denied", errors.New("not a directory")
		}
		entries, err := dir.ReadDir(51)
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, "operation_failed", err
		}
		if len(entries) > 50 {
			return nil, "operation_failed", errors.New("directory has more than 50 entries")
		}
		result := []fileEntry{}
		for _, entry := range entries {
			if entry.Name() == ".deployflow-trash" {
				continue
			}
			info, err := entry.Info()
			if err != nil {
				return nil, "operation_failed", err
			}
			kind := "file"
			if info.IsDir() {
				kind = "directory"
			} else if !info.Mode().IsRegular() {
				kind = "other"
			}
			result = append(result, fileEntry{Name: entry.Name(), Type: kind, Size: info.Size(), ModifiedAt: info.ModTime().UTC()})
		}
		return map[string]any{"entries": result}, "", nil
	case "file_stat":
		item, err := fileVersion(root, args.Path)
		if err != nil {
			return nil, "not_found", err
		}
		return item, "", nil
	case "file_trash":
		if args.ExpectedVersion == "" {
			return nil, "version_changed", errors.New("missing file version")
		}
		name := fmt.Sprintf("job-%d", j.ID)
		item, err := fileVersion(root, args.Path)
		if err != nil {
			if os.IsNotExist(err) {
				if existing, checkErr := fileVersion(root, ".deployflow-trash/"+name); checkErr == nil && existing.Version == args.ExpectedVersion {
					return map[string]any{"path": args.Path, "trash_job_id": j.ID, "size": existing.Size, "version": existing.Version}, "", nil
				}
			}
			return nil, "not_found", err
		}
		if item.Version != args.ExpectedVersion {
			return nil, "version_changed", errors.New("file changed")
		}
		if err := root.Mkdir(".deployflow-trash", 0700); err != nil && !os.IsExist(err) {
			return nil, "operation_failed", err
		}
		if err := moveInRoot(root, args.Path, ".deployflow-trash/"+name); err != nil {
			return nil, "operation_failed", err
		}
		return map[string]any{"path": args.Path, "trash_job_id": j.ID, "size": item.Size, "version": item.Version}, "", nil
	case "file_restore":
		if args.TrashJobID < 1 {
			return nil, "path_denied", errors.New("invalid trash job")
		}
		trash := fmt.Sprintf(".deployflow-trash/job-%d", args.TrashJobID)
		if _, err := root.Lstat(args.Path); err == nil {
			if _, trashErr := root.Lstat(trash); os.IsNotExist(trashErr) && args.ExpectedVersion != "" {
				if existing, versionErr := fileVersion(root, args.Path); versionErr == nil && existing.Version == args.ExpectedVersion {
					return map[string]any{"path": args.Path, "restored": true}, "", nil
				}
			}
			return nil, "destination_exists", errors.New("destination exists")
		} else if !os.IsNotExist(err) {
			return nil, "path_denied", err
		}
		if err := moveInRoot(root, trash, args.Path); err != nil {
			return nil, "operation_failed", err
		}
		return map[string]any{"path": args.Path, "restored": true}, "", nil
	default:
		return nil, "operation_failed", errors.New("unsupported file operation")
	}
}
func databaseURL(j operationCommand) (string, error) {
	if j.WorkspaceID < 1 || !aliasName.MatchString(j.Alias) {
		return "", errors.New("invalid database reference")
	}
	value := os.Getenv(fmt.Sprintf("DEPLOYFLOW_DATABASE_%d_%s_URL", j.WorkspaceID, j.Alias))
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "postgres" && parsed.Scheme != "postgresql" || parsed.Hostname() == "" || strings.TrimPrefix(parsed.Path, "/") == "" {
		return "", errors.New("database target is not configured")
	}
	return value, nil
}
func pgEnv(raw string) ([]string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	password, _ := u.User.Password()
	port := u.Port()
	if port == "" {
		port = "5432"
	}
	ssl := u.Query().Get("sslmode")
	if ssl == "" {
		ssl = "prefer"
	}
	return append(os.Environ(), "PGHOST="+u.Hostname(), "PGPORT="+port, "PGUSER="+u.User.Username(), "PGPASSWORD="+password, "PGDATABASE="+strings.TrimPrefix(u.Path, "/"), "PGSSLMODE="+ssl), nil
}
func backupPath(j operationCommand) (string, string, error) {
	root := os.Getenv("DEPLOYFLOW_BACKUP_ROOT")
	if !filepath.IsAbs(root) {
		return "", "", errors.New("backup storage is not configured")
	}
	relative := fmt.Sprintf("%d/%d.dump", j.WorkspaceID, j.ID)
	return root, relative, nil
}
func databaseOperation(ctx context.Context, j operationCommand) (any, string, error) {
	args, err := commandArgs(j)
	if err != nil {
		return nil, "operation_failed", err
	}
	dsn, err := databaseURL(j)
	if err != nil {
		return nil, "configuration_missing", err
	}
	root, relative, err := backupPath(j)
	if err != nil {
		return nil, "configuration_missing", err
	}
	if err := os.MkdirAll(filepath.Join(root, strconv.FormatInt(j.WorkspaceID, 10)), 0700); err != nil {
		return nil, "storage_failed", err
	}
	switch j.Kind {
	case "backup":
		env, err := pgEnv(dsn)
		if err != nil {
			return nil, "configuration_missing", err
		}
		final := filepath.Join(root, filepath.FromSlash(relative))
		temp := final + ".partial"
		defer os.Remove(temp)
		program := os.Getenv("DEPLOYFLOW_PG_DUMP_PATH")
		if program == "" {
			program = "pg_dump"
		}
		command := exec.CommandContext(ctx, program, "--format=custom", "--no-owner", "--no-acl", "--file", temp)
		command.Env = env
		if err := command.Run(); err != nil {
			return nil, "backup_failed", err
		}
		file, err := os.Open(temp)
		if err != nil {
			return nil, "storage_failed", err
		}
		hash := sha256.New()
		size, err := io.Copy(hash, file)
		file.Close()
		if err != nil || size == 0 {
			return nil, "storage_failed", errors.New("backup object is empty or unreadable")
		}
		if err := os.Rename(temp, final); err != nil {
			return nil, "storage_failed", err
		}
		stored, err := os.Open(final)
		if err != nil {
			return nil, "storage_failed", err
		}
		verify := sha256.New()
		storedSize, err := io.Copy(verify, stored)
		stored.Close()
		if err != nil || storedSize != size || hex.EncodeToString(verify.Sum(nil)) != hex.EncodeToString(hash.Sum(nil)) {
			return nil, "storage_failed", errors.New("stored backup integrity check failed")
		}
		return map[string]any{"object_key": relative, "bytes": size, "sha256": hex.EncodeToString(hash.Sum(nil)), "recovery_point_at": time.Now().UTC()}, "", nil
	case "restore_test":
		expected := fmt.Sprintf("%d/%d.dump", j.WorkspaceID, args.BackupJobID)
		if args.BackupJobID < 1 || args.ObjectKey != expected {
			return nil, "restore_failed", errors.New("invalid backup reference")
		}
		archive := filepath.Join(root, filepath.FromSlash(expected))
		if len(args.SHA256) != 64 {
			return nil, "restore_failed", errors.New("backup checksum missing")
		}
		stored, err := os.Open(archive)
		if err != nil {
			return nil, "restore_failed", err
		}
		verify := sha256.New()
		_, err = io.Copy(verify, stored)
		stored.Close()
		if err != nil || hex.EncodeToString(verify.Sum(nil)) != args.SHA256 {
			return nil, "restore_failed", errors.New("backup checksum mismatch")
		}
		admin := os.Getenv(fmt.Sprintf("DEPLOYFLOW_DATABASE_%d_%s_ADMIN_URL", j.WorkspaceID, j.Alias))
		if admin == "" {
			return nil, "configuration_missing", errors.New("restore admin target is not configured")
		}
		config, err := pgx.ParseConfig(admin)
		if err != nil {
			return nil, "configuration_missing", err
		}
		adminConn, err := pgx.ConnectConfig(ctx, config)
		if err != nil {
			return nil, "restore_failed", err
		}
		defer adminConn.Close(context.Background())
		temporary := fmt.Sprintf("deployflow_restore_%d_%d", j.WorkspaceID, j.ID)
		if _, err := adminConn.Exec(ctx, "CREATE DATABASE "+temporary); err != nil {
			return nil, "restore_failed", err
		}
		defer adminConn.Exec(context.Background(), "DROP DATABASE "+temporary+" WITH (FORCE)")
		restoreConfig := config.Copy()
		restoreConfig.Database = temporary
		env, err := pgEnv(admin)
		if err != nil {
			return nil, "configuration_missing", err
		}
		program := os.Getenv("DEPLOYFLOW_PG_RESTORE_PATH")
		if program == "" {
			program = "pg_restore"
		}
		command := exec.CommandContext(ctx, program, "--exit-on-error", "--no-owner", "--no-acl", "--dbname", temporary, archive)
		command.Env = env
		if err := command.Run(); err != nil {
			return nil, "restore_failed", err
		}
		check, err := pgx.ConnectConfig(ctx, restoreConfig)
		if err != nil {
			return nil, "validation_failed", err
		}
		defer check.Close(context.Background())
		validation := os.Getenv(fmt.Sprintf("DEPLOYFLOW_DATABASE_%d_%s_VALIDATION_SQL", j.WorkspaceID, j.Alias))
		if validation == "" {
			validation = "SELECT 1"
		}
		if !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(validation)), "SELECT ") || strings.Contains(validation, ";") {
			return nil, "configuration_missing", errors.New("validation query must be one SELECT")
		}
		var value any
		if err := check.QueryRow(ctx, validation).Scan(&value); err != nil {
			return nil, "validation_failed", err
		}
		return map[string]any{"validated": true, "validation_result": fmt.Sprint(value), "backup_job_id": args.BackupJobID}, "", nil
	default:
		return nil, "operation_failed", errors.New("unsupported database operation")
	}
}
func runOperation(ctx context.Context, v state, j operationCommand) error {
	if j.ID < 1 || j.WorkspaceID < 1 || len(j.LeaseOwner) != 32 {
		return errors.New("invalid operation command")
	}
	work, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		defer close(done)
		for {
			select {
			case <-work.Done():
				return
			case <-ticker.C:
				if err := request(work, "POST", v.APIURL+fmt.Sprintf("/api/v1/agent/operations/%d/report", j.ID), v.Credential, map[string]any{"lease_owner": j.LeaseOwner, "status": "renew"}, nil); err != nil {
					cancel()
					return
				}
			}
		}
	}()
	var result any
	var code string
	var err error
	if strings.HasPrefix(j.Kind, "file_") {
		result, code, err = fileOperation(j)
	} else {
		result, code, err = databaseOperation(work, j)
	}
	cancel()
	<-done
	status := "succeeded"
	if err != nil {
		status = "failed"
		result = nil
	}
	reportCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	if reportErr := request(reportCtx, "POST", v.APIURL+fmt.Sprintf("/api/v1/agent/operations/%d/report", j.ID), v.Credential, map[string]any{"lease_owner": j.LeaseOwner, "status": status, "error_code": code, "result": result}, nil); reportErr != nil {
		return reportErr
	}
	return nil
}
