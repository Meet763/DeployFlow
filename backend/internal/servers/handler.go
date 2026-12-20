package servers

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5/pgconn"
	"io"
	"net/http"
	"deployflow/backend/internal/identity"
	"deployflow/backend/internal/platform/httpapi"
	"deployflow/backend/internal/servers/model"
	"deployflow/backend/internal/servers/repository"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type Handler struct{ Repository repository.Postgres }

func fail(w http.ResponseWriter, status int, code, message string) {
	httpapi.Fail(w, status, httpapi.Failure{Code: code, Message: message})
}
func problem(w http.ResponseWriter, err error) {
	var pg *pgconn.PgError
	switch {
	case errors.Is(err, repository.ErrForbidden):
		fail(w, 403, "forbidden", "Server access denied.")
	case errors.Is(err, repository.ErrInvalidCode):
		fail(w, 401, "invalid_code", "Enrollment code is invalid or expired.")
	case errors.Is(err, repository.ErrInvalidCredential):
		fail(w, 401, "invalid_credential", "Server credential rejected.")
	case errors.As(err, &pg) && pg.Code == "23505":
		fail(w, 409, "duplicate_name", "Server name already exists.")
	default:
		fail(w, 503, "unavailable", "Server service unavailable.")
	}
}
func id(w http.ResponseWriter, r *http.Request, key string) (int64, bool) {
	v, e := strconv.ParseInt(r.PathValue(key), 10, 64)
	if e != nil || v < 1 {
		fail(w, 400, "invalid_id", "Invalid ID.")
		return 0, false
	}
	return v, true
}
func random() (string, []byte, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	s := base64.RawURLEncoding.EncodeToString(b)
	hash := sha256.Sum256([]byte(s))
	return s, hash[:], nil
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		fail(w, 400, "invalid_json", "Invalid request JSON.")
		return false
	}
	return true
}
func (h Handler) Create(w http.ResponseWriter, r *http.Request) {
	wid, ok := id(w, r, "workspace")
	if !ok {
		return
	}
	var v model.CreateRequest
	if !decode(w, r, &v) {
		return
	}
	v.Name = strings.TrimSpace(v.Name)
	if v.Name == "" || utf8.RuneCountInString(v.Name) > 100 {
		fail(w, 422, "invalid_name", "Use a server name of 1 to 100 characters.")
		return
	}
	code, hash, err := random()
	if err != nil {
		problem(w, err)
		return
	}
	server, err := h.Repository.Create(r.Context(), identity.UserID(r.Context()), wid, v.Name, hash)
	if err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 201, httpapi.Response{Message: "Server created. Enrollment code expires in 15 minutes.", Result: map[string]any{"server_id": server.ID, "name": server.Name, "enrollment_code": code, "expires_in_seconds": 900}})
}
func (h Handler) IssueCode(w http.ResponseWriter, r *http.Request) {
	wid, ok := id(w, r, "workspace")
	if !ok {
		return
	}
	sid, ok := id(w, r, "server")
	if !ok {
		return
	}
	code, hash, err := random()
	if err != nil {
		problem(w, err)
		return
	}
	if err := h.Repository.IssueCode(r.Context(), identity.UserID(r.Context()), wid, sid, hash); err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "New enrollment code expires in 15 minutes.", Result: map[string]any{"enrollment_code": code, "expires_in_seconds": 900}})
}
func (h Handler) List(w http.ResponseWriter, r *http.Request) {
	wid, ok := id(w, r, "workspace")
	if !ok {
		return
	}
	rows, err := h.Repository.List(r.Context(), identity.UserID(r.Context()), wid)
	if err != nil {
		problem(w, err)
		return
	}
	result := []map[string]any{}
	now := time.Now()
	for _, row := range rows {
		status := row.Status
		if status == "active" && !repository.Online(row.LastSeenAt, now) {
			status = "offline"
		}
		var caps any
		_ = json.Unmarshal(row.Capabilities, &caps)
		result = append(result, map[string]any{"id": row.ID, "name": row.Name, "status": status, "online": repository.Online(row.LastSeenAt, now), "last_seen_at": row.LastSeenAt, "capabilities": caps, "credential_version": row.CredentialVersion})
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Servers loaded.", Result: result})
}
func (h Handler) Revoke(w http.ResponseWriter, r *http.Request) {
	wid, ok := id(w, r, "workspace")
	if !ok {
		return
	}
	sid, ok := id(w, r, "server")
	if !ok {
		return
	}
	if err := h.Repository.Revoke(r.Context(), identity.UserID(r.Context()), wid, sid); err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Server revoked.", Result: map[string]bool{"revoked": true}})
}
func (h Handler) Enroll(w http.ResponseWriter, r *http.Request) {
	var v struct {
		Code string `json:"code"`
	}
	if !decode(w, r, &v) {
		return
	}
	if len(v.Code) != 43 {
		problem(w, repository.ErrInvalidCode)
		return
	}
	hash := sha256.Sum256([]byte(v.Code))
	credential, credentialHash, err := random()
	if err != nil {
		problem(w, err)
		return
	}
	result, err := h.Repository.Enroll(r.Context(), hash[:], credentialHash)
	if err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Agent enrolled.", Result: model.EnrollmentResponse{ServerID: result.ServerID, WorkspaceID: result.WorkspaceID, Credential: credential, CredentialVersion: result.CredentialVersion}})
}
func (h Handler) agent(w http.ResponseWriter, r *http.Request) (repository.Server, []byte, bool) {
	bearer := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if len(bearer) != 43 || bearer == r.Header.Get("Authorization") {
		problem(w, repository.ErrInvalidCredential)
		return repository.Server{}, nil, false
	}
	hash := sha256.Sum256([]byte(bearer))
	server, err := h.Repository.Authenticate(r.Context(), hash[:])
	if err != nil {
		problem(w, err)
		return repository.Server{}, nil, false
	}
	return server, hash[:], true
}
func (h Handler) Heartbeat(w http.ResponseWriter, r *http.Request) {
	server, hash, ok := h.agent(w, r)
	if !ok {
		return
	}
	var v model.HeartbeatRequest
	if !decode(w, r, &v) {
		return
	}
	if len(v.Capabilities) == 0 {
		v.Capabilities = []byte("{}")
	}
	if len(v.Capabilities) > 2048 || v.Capabilities[0] != '{' || !json.Valid(v.Capabilities) {
		fail(w, 422, "invalid_capabilities", "Capabilities must be a JSON object up to 2 KiB.")
		return
	}
	if err := h.Repository.Heartbeat(r.Context(), server.ID, hash, v.Capabilities); err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Heartbeat recorded.", Result: map[string]any{"server_id": server.ID, "poll_after_seconds": 20}})
}
func (h Handler) Commands(w http.ResponseWriter, r *http.Request) {
	server, _, ok := h.agent(w, r)
	if !ok {
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Commands loaded.", Result: map[string]any{"server_id": server.ID, "commands": []any{}, "poll_after_seconds": 20}})
}
func (h Handler) Rotate(w http.ResponseWriter, r *http.Request) {
	server, hash, ok := h.agent(w, r)
	if !ok {
		return
	}
	credential, newHash, err := random()
	if err != nil {
		problem(w, err)
		return
	}
	version, err := h.Repository.Rotate(r.Context(), server.ID, hash, newHash)
	if err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Credential rotated.", Result: map[string]any{"credential": credential, "credential_version": version}})
}
