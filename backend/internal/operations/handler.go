package operations

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"deployflow/backend/internal/identity"
	"deployflow/backend/internal/operations/repository"
	"deployflow/backend/internal/platform/httpapi"
	serverrepo "deployflow/backend/internal/servers/repository"
)

type Handler struct {
	Repository repository.Postgres
	Servers    serverrepo.Postgres
}

var aliasPattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,31}$`)
var relativePattern = regexp.MustCompile(`^[a-zA-Z0-9._/ -]{0,240}$`)

func fail(w http.ResponseWriter, status int, code, message string) {
	httpapi.Fail(w, status, httpapi.Failure{Code: code, Message: message})
}
func id(w http.ResponseWriter, r *http.Request, key string) (int64, bool) {
	v, e := strconv.ParseInt(r.PathValue(key), 10, 64)
	if e != nil || v < 1 {
		fail(w, 400, "invalid_id", "Invalid ID.")
		return 0, false
	}
	return v, true
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		fail(w, 400, "invalid_json", "Invalid request JSON.")
		return false
	}
	return true
}
func problem(w http.ResponseWriter, err error) {
	var pg *pgconn.PgError
	switch {
	case errors.Is(err, repository.ErrForbidden):
		fail(w, 403, "forbidden", "Operation access denied.")
	case errors.Is(err, repository.ErrConflict), errors.As(err, &pg) && pg.Code == "23505":
		fail(w, 409, "conflict", "Operation conflicts with current state.")
	case errors.Is(err, repository.ErrStale):
		fail(w, 409, "stale_job", "Operation lease expired.")
	case errors.Is(err, repository.ErrInvalid):
		fail(w, 422, "invalid_operation", "Invalid operation.")
	default:
		fail(w, 503, "unavailable", "Operation service unavailable.")
	}
}
func validRelative(path string) bool {
	return path != "" && path != "." && relativePattern.MatchString(path) && !strings.HasPrefix(path, "/") && !strings.Contains(path, "..") && !strings.Contains(path, "\\") && !strings.HasPrefix(path, ".deployflow-trash") && !strings.Contains(path, "/.deployflow-trash")
}
func (h Handler) RegisterFileRoot(w http.ResponseWriter, r *http.Request) { h.register(w, r, "file") }
func (h Handler) RegisterDatabase(w http.ResponseWriter, r *http.Request) {
	h.register(w, r, "database")
}
func (h Handler) register(w http.ResponseWriter, r *http.Request, kind string) {
	wid, ok := id(w, r, "workspace")
	if !ok {
		return
	}
	var v struct {
		ServerID      int64  `json:"server_id"`
		EnvironmentID *int64 `json:"environment_id"`
		Name          string `json:"name"`
		Alias         string `json:"alias"`
	}
	if !decode(w, r, &v) {
		return
	}
	if v.ServerID < 1 || len(v.Name) < 1 || len(v.Name) > 100 || !aliasPattern.MatchString(v.Alias) {
		fail(w, 422, "invalid_resource", "Invalid resource settings.")
		return
	}
	result, err := h.Repository.Register(r.Context(), identity.UserID(r.Context()), wid, v.ServerID, v.EnvironmentID, v.Name, v.Alias, kind)
	if err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 201, httpapi.Response{Message: "Resource registered.", Result: result})
}
func (h Handler) FileRoots(w http.ResponseWriter, r *http.Request) { h.resources(w, r, "file") }
func (h Handler) Databases(w http.ResponseWriter, r *http.Request) { h.resources(w, r, "database") }
func (h Handler) resources(w http.ResponseWriter, r *http.Request, kind string) {
	wid, ok := id(w, r, "workspace")
	if !ok {
		return
	}
	result, err := h.Repository.Resources(r.Context(), identity.UserID(r.Context()), wid, kind)
	if err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Resources loaded.", Result: result})
}
func (h Handler) SetPolicy(w http.ResponseWriter, r *http.Request) {
	wid, ok := id(w, r, "workspace")
	if !ok {
		return
	}
	rid, ok := id(w, r, "resource")
	if !ok {
		return
	}
	var v struct {
		IntervalHours int  `json:"interval_hours"`
		RetentionDays int  `json:"retention_days"`
		Enabled       bool `json:"enabled"`
	}
	if !decode(w, r, &v) {
		return
	}
	if v.IntervalHours < 1 || v.IntervalHours > 168 || v.RetentionDays < 1 || v.RetentionDays > 365 {
		fail(w, 422, "invalid_policy", "Invalid backup policy.")
		return
	}
	result, err := h.Repository.SetPolicy(r.Context(), identity.UserID(r.Context()), wid, rid, v.IntervalHours, v.RetentionDays, v.Enabled)
	if err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Backup policy saved.", Result: result})
}
func (h Handler) FileJob(w http.ResponseWriter, r *http.Request)     { h.job(w, r, true) }
func (h Handler) DatabaseJob(w http.ResponseWriter, r *http.Request) { h.job(w, r, false) }
func (h Handler) job(w http.ResponseWriter, r *http.Request, file bool) {
	wid, ok := id(w, r, "workspace")
	if !ok {
		return
	}
	rid, ok := id(w, r, "resource")
	if !ok {
		return
	}
	var v struct {
		Kind            string `json:"kind"`
		Path            string `json:"path"`
		ExpectedVersion string `json:"expected_version"`
		TrashJobID      int64  `json:"trash_job_id"`
		BackupJobID     int64  `json:"backup_job_id"`
		IdempotencyKey  string `json:"idempotency_key"`
		Confirmed       bool   `json:"confirmed"`
	}
	if !decode(w, r, &v) {
		return
	}
	if len(v.IdempotencyKey) < 8 || len(v.IdempotencyKey) > 128 {
		fail(w, 422, "invalid_request", "Invalid idempotency key.")
		return
	}
	args := map[string]any{}
	if file {
		switch v.Kind {
		case "file_list":
			if v.Path != "" && !validRelative(v.Path) {
				fail(w, 422, "invalid_path", "Invalid relative path.")
				return
			}
			args["path"] = v.Path
		case "file_stat":
			if !validRelative(v.Path) {
				fail(w, 422, "invalid_path", "Invalid relative path.")
				return
			}
			args["path"] = v.Path
		case "file_trash":
			if !v.Confirmed || !validRelative(v.Path) || v.ExpectedVersion == "" || len(v.ExpectedVersion) > 128 {
				fail(w, 422, "confirmation_required", "Confirm the path and version before trashing.")
				return
			}
			args["path"] = v.Path
			args["expected_version"] = v.ExpectedVersion
		case "file_restore":
			if !v.Confirmed || v.TrashJobID < 1 {
				fail(w, 422, "confirmation_required", "Confirm the trash item before restoring.")
				return
			}
			args["trash_job_id"] = v.TrashJobID
		default:
			fail(w, 422, "invalid_operation", "Invalid file operation.")
			return
		}
	} else {
		switch v.Kind {
		case "backup":
		case "restore_test":
			if v.BackupJobID < 1 {
				fail(w, 422, "invalid_backup", "Select a completed backup.")
				return
			}
			args["backup_job_id"] = v.BackupJobID
		default:
			fail(w, 422, "invalid_operation", "Invalid database operation.")
			return
		}
	}
	raw, _ := json.Marshal(args)
	job, err := h.Repository.Request(r.Context(), repository.NewJob{WorkspaceID: wid, UserID: identity.UserID(r.Context()), ResourceID: rid, Kind: v.Kind, IdempotencyKey: v.IdempotencyKey, Args: raw})
	if err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 202, httpapi.Response{Message: "Operation queued.", Result: job})
}
func (h Handler) Jobs(w http.ResponseWriter, r *http.Request) {
	wid, ok := id(w, r, "workspace")
	if !ok {
		return
	}
	rows, err := h.Repository.Jobs(r.Context(), identity.UserID(r.Context()), wid)
	if err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Operations loaded.", Result: rows})
}
func (h Handler) Job(w http.ResponseWriter, r *http.Request) {
	wid, ok := id(w, r, "workspace")
	if !ok {
		return
	}
	jid, ok := id(w, r, "job")
	if !ok {
		return
	}
	job, err := h.Repository.Job(r.Context(), identity.UserID(r.Context()), wid, jid)
	if err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Operation loaded.", Result: job})
}
func (h Handler) agent(w http.ResponseWriter, r *http.Request) (int64, bool) {
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") || len(auth) != 50 {
		fail(w, 401, "invalid_credential", "Server credential rejected.")
		return 0, false
	}
	sum := sha256.Sum256([]byte(strings.TrimPrefix(auth, "Bearer ")))
	server, err := h.Servers.Authenticate(r.Context(), sum[:])
	if err != nil {
		fail(w, 401, "invalid_credential", "Server credential rejected.")
		return 0, false
	}
	return server.ID, true
}
func (h Handler) Commands(w http.ResponseWriter, r *http.Request) {
	sid, ok := h.agent(w, r)
	if !ok {
		return
	}
	var token [24]byte
	if _, err := rand.Read(token[:]); err != nil {
		problem(w, err)
		return
	}
	job, err := h.Repository.Claim(r.Context(), sid, base64.RawURLEncoding.EncodeToString(token[:]))
	if errors.Is(err, pgx.ErrNoRows) {
		httpapi.Write(w, 200, httpapi.Response{Message: "Commands loaded.", Result: map[string]any{"commands": []any{}}})
		return
	}
	if err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Commands loaded.", Result: map[string]any{"commands": []repository.Job{job}}})
}
func (h Handler) Report(w http.ResponseWriter, r *http.Request) {
	sid, ok := h.agent(w, r)
	if !ok {
		return
	}
	jid, ok := id(w, r, "job")
	if !ok {
		return
	}
	var v struct {
		LeaseOwner string          `json:"lease_owner"`
		Status     string          `json:"status"`
		ErrorCode  string          `json:"error_code"`
		Result     json.RawMessage `json:"result"`
	}
	if !decode(w, r, &v) {
		return
	}
	if len(v.LeaseOwner) != 32 {
		fail(w, 422, "invalid_report", "Invalid operation report.")
		return
	}
	job, err := h.Repository.Report(r.Context(), repository.Report{ServerID: sid, JobID: jid, LeaseOwner: v.LeaseOwner, Status: v.Status, ErrorCode: v.ErrorCode, Result: v.Result})
	if err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Operation report accepted.", Result: job})
}
