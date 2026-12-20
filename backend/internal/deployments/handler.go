package deployments

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"deployflow/backend/internal/deployments/repository"
	"deployflow/backend/internal/identity"
	"deployflow/backend/internal/platform/httpapi"
	serverrepo "deployflow/backend/internal/servers/repository"
)

type Handler struct {
	Repository repository.Postgres
	Servers    serverrepo.Postgres
	Verifier   Verifier
}

func failure(w http.ResponseWriter, status int, code, message string) {
	httpapi.Fail(w, status, httpapi.Failure{Code: code, Message: message})
}
func parseID(w http.ResponseWriter, r *http.Request, key string) (int64, bool) {
	n, e := strconv.ParseInt(r.PathValue(key), 10, 64)
	if e != nil || n < 1 {
		failure(w, 400, "invalid_id", "Invalid ID.")
		return 0, false
	}
	return n, true
}
func body(w http.ResponseWriter, r *http.Request, v any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		failure(w, 400, "invalid_json", "Invalid request JSON.")
		return false
	}
	return true
}
func issue(w http.ResponseWriter, err error) {
	var pg *pgconn.PgError
	switch {
	case errors.Is(err, repository.ErrForbidden):
		failure(w, 403, "forbidden", "Deployment access denied.")
	case errors.Is(err, repository.ErrConflict):
		failure(w, 409, "conflict", "Deployment conflicts with current state.")
	case errors.As(err, &pg) && pg.Code == "23505":
		failure(w, 409, "conflict", "Deployment conflicts with current state.")
	case errors.Is(err, repository.ErrStale):
		failure(w, 409, "stale_job", "Job lease is no longer valid.")
	case errors.Is(err, ErrUnverified):
		failure(w, 422, "unverified", "Build evidence could not be verified.")
	default:
		failure(w, 503, "unavailable", "Deployment service unavailable.")
	}
}
func (h Handler) SubmitBuild(w http.ResponseWriter, r *http.Request) {
	wid, ok := parseID(w, r, "workspace")
	if !ok {
		return
	}
	pid, ok := parseID(w, r, "project")
	if !ok {
		return
	}
	// Explicit fields keep wire names stable for workflow clients.
	var input struct {
		WorkflowID      int64  `json:"workflow_id"`
		RunID           int64  `json:"run_id"`
		RunAttempt      int    `json:"run_attempt"`
		CommitSHA       string `json:"commit_sha"`
		ImageRepository string `json:"image_repository"`
		ImageDigest     string `json:"image_digest"`
		OIDCToken       string `json:"oidc_token"`
	}
	if !body(w, r, &input) {
		return
	}
	source, err := h.Repository.BuildSource(r.Context(), wid, pid)
	if err != nil {
		issue(w, err)
		return
	}
	evidence := BuildEvidence{ProjectID: pid, RepositoryID: source.RepositoryID, InstallationID: source.InstallationID, WorkflowID: input.WorkflowID, RunID: input.RunID, RunAttempt: input.RunAttempt, FullName: source.FullName, Branch: source.Branch, CommitSHA: input.CommitSHA, ImageRepository: input.ImageRepository, ImageDigest: input.ImageDigest, OIDCToken: input.OIDCToken}
	if err = h.Verifier.VerifySubmission(r.Context(), evidence); err != nil {
		issue(w, err)
		return
	}
	submission, err := h.Repository.SubmitBuild(r.Context(), repository.Submission{Build: repository.Build{ProjectID: pid, RepositoryID: source.RepositoryID, WorkflowID: input.WorkflowID, RunID: input.RunID, RunAttempt: input.RunAttempt, CommitSHA: input.CommitSHA, Branch: source.Branch, ImageRepository: input.ImageRepository, ImageDigest: input.ImageDigest}, InstallationID: source.InstallationID})
	if err != nil {
		issue(w, err)
		return
	}
	httpapi.Write(w, 202, httpapi.Response{Message: "Build submitted for workflow completion verification.", Result: map[string]any{"submission_id": submission.ID, "status": submission.Status}})
}
func (h Handler) Configure(w http.ResponseWriter, r *http.Request) {
	wid, ok := parseID(w, r, "workspace")
	if !ok {
		return
	}
	pid, ok := parseID(w, r, "project")
	if !ok {
		return
	}
	eid, ok := parseID(w, r, "environment")
	if !ok {
		return
	}
	var v struct {
		ServerID      int64  `json:"server_id"`
		ContainerPort int    `json:"container_port"`
		TrafficPort   int    `json:"traffic_port"`
		HealthPath    string `json:"health_path"`
	}
	if !body(w, r, &v) {
		return
	}
	if v.ServerID < 1 || v.ContainerPort < 1 || v.ContainerPort > 65535 || v.TrafficPort < 1024 || v.TrafficPort > 65535 || !regexp.MustCompile(`^/[a-zA-Z0-9/_-]{0,200}$`).MatchString(v.HealthPath) {
		failure(w, 422, "invalid_target", "Invalid deployment target.")
		return
	}
	target, err := h.Repository.Configure(r.Context(), identity.UserID(r.Context()), wid, pid, eid, v.ServerID, v.ContainerPort, v.TrafficPort, v.HealthPath)
	if err != nil {
		issue(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Deployment target configured.", Result: target})
}
func (h Handler) Target(w http.ResponseWriter, r *http.Request) {
	wid, ok := parseID(w, r, "workspace")
	if !ok {
		return
	}
	pid, ok := parseID(w, r, "project")
	if !ok {
		return
	}
	eid, ok := parseID(w, r, "environment")
	if !ok {
		return
	}
	target, err := h.Repository.TargetForUser(r.Context(), identity.UserID(r.Context()), wid, pid, eid)
	if err != nil {
		issue(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Deployment target loaded.", Result: target})
}
func (h Handler) Request(w http.ResponseWriter, r *http.Request) {
	wid, ok := parseID(w, r, "workspace")
	if !ok {
		return
	}
	pid, ok := parseID(w, r, "project")
	if !ok {
		return
	}
	eid, ok := parseID(w, r, "environment")
	if !ok {
		return
	}
	var v struct {
		ReleaseID      int64  `json:"release_id"`
		IdempotencyKey string `json:"idempotency_key"`
		Operation      string `json:"operation"`
	}
	if !body(w, r, &v) {
		return
	}
	if v.ReleaseID < 1 || len(v.IdempotencyKey) < 8 || len(v.IdempotencyKey) > 128 || (v.Operation != "deploy" && v.Operation != "rollback") {
		failure(w, 422, "invalid_request", "Invalid deployment request.")
		return
	}
	job, err := h.Repository.Request(r.Context(), repository.RequestJob{UserID: identity.UserID(r.Context()), WorkspaceID: wid, ProjectID: pid, EnvironmentID: eid, ReleaseID: v.ReleaseID, IdempotencyKey: v.IdempotencyKey, Operation: v.Operation})
	if err != nil {
		issue(w, err)
		return
	}
	httpapi.Write(w, 202, httpapi.Response{Message: "Deployment queued.", Result: job})
}
func (h Handler) Releases(w http.ResponseWriter, r *http.Request) {
	wid, ok := parseID(w, r, "workspace")
	if !ok {
		return
	}
	pid, ok := parseID(w, r, "project")
	if !ok {
		return
	}
	if err := h.Repository.ProjectAccess(r.Context(), identity.UserID(r.Context()), wid, pid); err != nil {
		issue(w, err)
		return
	}
	rows, err := h.Repository.Releases(r.Context(), identity.UserID(r.Context()), wid, pid)
	if err != nil {
		issue(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Releases loaded.", Result: rows})
}
func (h Handler) BuildStatus(w http.ResponseWriter, r *http.Request) {
	wid, ok := parseID(w, r, "workspace")
	if !ok {
		return
	}
	pid, ok := parseID(w, r, "project")
	if !ok {
		return
	}
	sid, ok := parseID(w, r, "submission")
	if !ok {
		return
	}
	result, err := h.Repository.SubmissionStatus(r.Context(), identity.UserID(r.Context()), wid, pid, sid)
	if err != nil {
		issue(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Build status loaded.", Result: result})
}
func (h Handler) Jobs(w http.ResponseWriter, r *http.Request) {
	wid, ok := parseID(w, r, "workspace")
	if !ok {
		return
	}
	pid, ok := parseID(w, r, "project")
	if !ok {
		return
	}
	eid, ok := parseID(w, r, "environment")
	if !ok {
		return
	}
	if err := h.Repository.ProjectAccess(r.Context(), identity.UserID(r.Context()), wid, pid); err != nil {
		issue(w, err)
		return
	}
	rows, err := h.Repository.Jobs(r.Context(), identity.UserID(r.Context()), wid, pid, eid)
	if err != nil {
		issue(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Deployments loaded.", Result: rows})
}
func (h Handler) Events(w http.ResponseWriter, r *http.Request) {
	wid, ok := parseID(w, r, "workspace")
	if !ok {
		return
	}
	pid, ok := parseID(w, r, "project")
	if !ok {
		return
	}
	eid, ok := parseID(w, r, "environment")
	if !ok {
		return
	}
	jid, ok := parseID(w, r, "job")
	if !ok {
		return
	}
	events, err := h.Repository.Events(r.Context(), identity.UserID(r.Context()), wid, pid, eid, jid)
	if err != nil {
		issue(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Deployment events loaded.", Result: events})
}
func (h Handler) agent(w http.ResponseWriter, r *http.Request) (int64, bool) {
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") || len(auth) != 50 {
		failure(w, 401, "invalid_credential", "Server credential rejected.")
		return 0, false
	}
	sum := sha256.Sum256([]byte(strings.TrimPrefix(auth, "Bearer ")))
	server, err := h.Servers.Authenticate(r.Context(), sum[:])
	if err != nil {
		failure(w, 401, "invalid_credential", "Server credential rejected.")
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
		issue(w, err)
		return
	}
	owner := base64.RawURLEncoding.EncodeToString(token[:])
	job, err := h.Repository.Claim(r.Context(), sid, owner)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpapi.Write(w, 200, httpapi.Response{Message: "Commands loaded.", Result: map[string]any{"commands": []any{}}})
			return
		}
		issue(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Commands loaded.", Result: map[string]any{"commands": []repository.Job{job}}})
}
func (h Handler) Targets(w http.ResponseWriter, r *http.Request) {
	sid, ok := h.agent(w, r)
	if !ok {
		return
	}
	targets, err := h.Repository.Targets(r.Context(), sid)
	if err != nil {
		issue(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Targets loaded.", Result: targets})
}
func (h Handler) Report(w http.ResponseWriter, r *http.Request) {
	sid, ok := h.agent(w, r)
	if !ok {
		return
	}
	jobID, ok := parseID(w, r, "job")
	if !ok {
		return
	}
	var v struct {
		Generation int64  `json:"generation"`
		LeaseOwner string `json:"lease_owner"`
		Status     string `json:"status"`
		Failure    string `json:"failure"`
	}
	if !body(w, r, &v) {
		return
	}
	if v.Generation < 1 || len(v.LeaseOwner) != 32 || len(v.Failure) > 500 {
		failure(w, 422, "invalid_report", "Invalid deployment report.")
		return
	}
	job, err := h.Repository.Advance(r.Context(), repository.Report{ServerID: sid, JobID: jobID, Generation: v.Generation, LeaseOwner: v.LeaseOwner, Status: v.Status, Failure: v.Failure})
	if err != nil {
		issue(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Deployment report accepted.", Result: job})
}
