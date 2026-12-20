package github

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"io"
	"net/http"
	"net/url"
	"os"
	"deployflow/backend/internal/github/model"
	"deployflow/backend/internal/github/repository"
	"deployflow/backend/internal/identity"
	"deployflow/backend/internal/platform/httpapi"
	"strconv"
	"strings"
)

type Handler struct {
	Repository    repository.Postgres
	Provider      Provider
	AppSlug       string
	AppID         int64
	WebhookSecret string
	Configured    bool
}

func fail(w http.ResponseWriter, status int, code, message string) {
	httpapi.Fail(w, status, httpapi.Failure{Code: code, Message: message})
}
func problem(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, repository.ErrForbidden), errors.Is(err, ErrDenied):
		fail(w, 403, "forbidden", "Repository access denied.")
	case errors.Is(err, repository.ErrConflict):
		fail(w, 409, "installation_bound", "This installation is connected to another workspace.")
	case errors.Is(err, ErrMissing), errors.Is(err, pgx.ErrNoRows):
		fail(w, 404, "not_found", "Repository or connection not found.")
	default:
		fail(w, 503, "github_unavailable", "GitHub connection is unavailable.")
	}
}
func number(w http.ResponseWriter, r *http.Request, key string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(key), 10, 64)
	if err != nil || id < 1 {
		fail(w, 400, "invalid_id", "Invalid resource ID.")
		return 0, false
	}
	return id, true
}
func writable(role string) bool { return role == "owner" || role == "admin" }
func (h Handler) PublicLookup(w http.ResponseWriter, r *http.Request) {
	full := r.URL.Query().Get("full_name")
	if !validFullName(full) {
		fail(w, 400, "invalid_repository", "Enter an owner/repository name.")
		return
	}
	repo, err := h.Provider.PublicRepo(r.Context(), full)
	if err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Public repository found.", Result: repo})
}
func (h Handler) BeginSetup(w http.ResponseWriter, r *http.Request) {
	wid, ok := number(w, r, "workspace")
	if !ok {
		return
	}
	role, err := h.Repository.Role(r.Context(), identity.UserID(r.Context()), wid)
	if err != nil {
		problem(w, err)
		return
	}
	if !writable(role) {
		problem(w, repository.ErrForbidden)
		return
	}
	if !h.Configured || h.AppSlug == "" {
		fail(w, 503, "app_unconfigured", "GitHub App is not configured.")
		return
	}
	var bytes [32]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		problem(w, err)
		return
	}
	state := hex.EncodeToString(bytes[:])
	hash := sha256.Sum256([]byte(state))
	if err := h.Repository.StoreState(r.Context(), hash[:], identity.UserID(r.Context()), wid); err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "GitHub installation ready.", Result: map[string]string{"url": InstallURL(h.AppSlug, state)}})
}
func (h Handler) Callback(w http.ResponseWriter, r *http.Request) {
	state := r.URL.Query().Get("state")
	code := r.URL.Query().Get("code")
	id, err := strconv.ParseInt(r.URL.Query().Get("installation_id"), 10, 64)
	if len(state) != 64 || id < 1 || err != nil || code == "" {
		fail(w, 400, "invalid_callback", "Invalid GitHub callback.")
		return
	}
	raw, err := hex.DecodeString(state)
	if err != nil || len(raw) != 32 {
		fail(w, 400, "invalid_callback", "Invalid GitHub callback.")
		return
	}
	hash := sha256.Sum256([]byte(state))
	wid, err := h.Repository.ConsumeState(r.Context(), hash[:], identity.UserID(r.Context()))
	if err != nil {
		problem(w, err)
		return
	}
	role, err := h.Repository.Role(r.Context(), identity.UserID(r.Context()), wid)
	if err != nil || !writable(role) {
		problem(w, repository.ErrForbidden)
		return
	}
	authorizedRepos, err := h.Provider.UserAccessibleRepos(r.Context(), code, id)
	if err != nil {
		problem(w, err)
		return
	}
	if len(authorizedRepos) == 0 {
		problem(w, ErrDenied)
		return
	}
	installation, err := h.Provider.Installation(r.Context(), id)
	if err != nil {
		problem(w, err)
		return
	}
	if installation.ID != id || installation.AppID != h.AppID || installation.Account.ID < 1 || installation.SuspendedAt != nil {
		problem(w, ErrDenied)
		return
	}
	repositoryIDs := make([]int64, 0, len(authorizedRepos))
	for _, repo := range authorizedRepos {
		if repo.ID > 0 {
			repositoryIDs = append(repositoryIDs, repo.ID)
		}
	}
	if err := h.Repository.BindInstallation(r.Context(), repository.BindInstallationParams{UserID: identity.UserID(r.Context()), WorkspaceID: wid, InstallationID: id, AccountID: installation.Account.ID, AccountLogin: installation.Account.Login, RepositoryIDs: repositoryIDs}); err != nil {
		problem(w, err)
		return
	}
	http.Redirect(w, r, "/?github_connected="+strconv.FormatInt(wid, 10)+"#projects", http.StatusSeeOther)
}
func (h Handler) Installations(w http.ResponseWriter, r *http.Request) {
	wid, ok := number(w, r, "workspace")
	if !ok {
		return
	}
	list, err := h.Repository.Installations(r.Context(), identity.UserID(r.Context()), wid)
	if err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Installations loaded.", Result: list})
}
func (h Handler) InstallationRepos(w http.ResponseWriter, r *http.Request) {
	wid, ok := number(w, r, "workspace")
	if !ok {
		return
	}
	id, ok := number(w, r, "installation")
	if !ok {
		return
	}
	status, err := h.Repository.InstallationWorkspace(r.Context(), identity.UserID(r.Context()), wid, id)
	if err != nil {
		problem(w, err)
		return
	}
	if status != "active" {
		problem(w, ErrDenied)
		return
	}
	installation, err := h.Provider.Installation(r.Context(), id)
	if err != nil {
		problem(w, err)
		return
	}
	if installation.ID != id || installation.AppID != h.AppID || installation.SuspendedAt != nil {
		problem(w, ErrDenied)
		return
	}
	repos, err := h.Provider.InstallationRepos(r.Context(), id)
	if err != nil {
		problem(w, err)
		return
	}
	allowed, err := h.Repository.AllowedRepositoryIDs(r.Context(), id)
	if err != nil {
		problem(w, err)
		return
	}
	filtered := make([]Repo, 0, len(repos))
	for _, repo := range repos {
		if allowed[repo.ID] {
			filtered = append(filtered, repo)
		}
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Repositories loaded.", Result: filtered})
}
func (h Handler) Branches(w http.ResponseWriter, r *http.Request) {
	wid, ok := number(w, r, "workspace")
	if !ok {
		return
	}
	_, ok = number(w, r, "project")
	if !ok {
		return
	}
	pid, _ := strconv.ParseInt(r.PathValue("project"), 10, 64)
	_, err := h.Repository.ProjectRole(r.Context(), identity.UserID(r.Context()), wid, pid)
	if err != nil {
		problem(w, err)
		return
	}
	full := r.URL.Query().Get("full_name")
	if !validFullName(full) {
		fail(w, 400, "invalid_repository", "Invalid repository name.")
		return
	}
	installationID, _ := strconv.ParseInt(r.URL.Query().Get("installation_id"), 10, 64)
	if installationID > 0 {
		status, err := h.Repository.InstallationWorkspace(r.Context(), identity.UserID(r.Context()), wid, installationID)
		if err != nil || status != "active" {
			problem(w, ErrDenied)
			return
		}
		repos, err := h.Provider.InstallationRepos(r.Context(), installationID)
		if err != nil {
			problem(w, err)
			return
		}
		allowed, err := h.Repository.AllowedRepositoryIDs(r.Context(), installationID)
		if err != nil {
			problem(w, err)
			return
		}
		found := false
		for _, repo := range repos {
			if allowed[repo.ID] && strings.EqualFold(repo.FullName, full) {
				found = true
				full = repo.FullName
				break
			}
		}
		if !found {
			problem(w, ErrDenied)
			return
		}
	} else {
		repo, err := h.Provider.PublicRepo(r.Context(), full)
		if err != nil {
			problem(w, err)
			return
		}
		full = repo.FullName
	}
	branches, err := h.Provider.Branches(r.Context(), installationID, full)
	if err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Branches loaded.", Result: branches})
}
func (h Handler) GetConnection(w http.ResponseWriter, r *http.Request) {
	wid, ok := number(w, r, "workspace")
	if !ok {
		return
	}
	pid, ok := number(w, r, "project")
	if !ok {
		return
	}
	connection, err := h.Repository.Connection(r.Context(), identity.UserID(r.Context()), wid, pid)
	if errors.Is(err, pgx.ErrNoRows) {
		httpapi.Write(w, 200, httpapi.Response{Message: "No repository connected.", Result: nil})
		return
	}
	if err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Repository connection loaded.", Result: connection})
}
func (h Handler) SelectRepository(w http.ResponseWriter, r *http.Request) {
	wid, ok := number(w, r, "workspace")
	if !ok {
		return
	}
	pid, ok := number(w, r, "project")
	if !ok {
		return
	}
	role, err := h.Repository.ProjectRole(r.Context(), identity.UserID(r.Context()), wid, pid)
	if err != nil || !writable(role) {
		problem(w, repository.ErrForbidden)
		return
	}
	var request model.SelectRepositoryRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&request) != nil || decoder.Decode(new(any)) != io.EOF || !validFullName(request.FullName) || request.InstallationID < 0 || request.Branch == "" || len(request.Branch) > 250 {
		fail(w, 400, "invalid_repository", "Choose a repository and branch.")
		return
	}
	var selected Repo
	if request.InstallationID > 0 {
		status, err := h.Repository.InstallationWorkspace(r.Context(), identity.UserID(r.Context()), wid, request.InstallationID)
		if err != nil || status != "active" {
			problem(w, ErrDenied)
			return
		}
		installation, err := h.Provider.Installation(r.Context(), request.InstallationID)
		if err != nil || installation.AppID != h.AppID || installation.SuspendedAt != nil {
			problem(w, ErrDenied)
			return
		}
		repos, err := h.Provider.InstallationRepos(r.Context(), request.InstallationID)
		if err != nil {
			problem(w, err)
			return
		}
		allowed, err := h.Repository.AllowedRepositoryIDs(r.Context(), request.InstallationID)
		if err != nil {
			problem(w, err)
			return
		}
		for _, repo := range repos {
			if allowed[repo.ID] && strings.EqualFold(repo.FullName, request.FullName) {
				selected = repo
				break
			}
		}
		if selected.ID == 0 {
			problem(w, ErrDenied)
			return
		}
	} else {
		selected, err = h.Provider.PublicRepo(r.Context(), request.FullName)
		if err != nil {
			problem(w, err)
			return
		}
	}
	if selected.Archived {
		fail(w, 422, "archived_repository", "Archived repositories cannot be connected.")
		return
	}
	branches, err := h.Provider.Branches(r.Context(), request.InstallationID, selected.FullName)
	if err != nil {
		problem(w, err)
		return
	}
	found := false
	for _, branch := range branches {
		if branch.Name == request.Branch {
			found = true
			break
		}
	}
	if !found {
		fail(w, 422, "invalid_branch", "Branch was not found.")
		return
	}
	err = h.Repository.BindRepository(r.Context(), repository.BindParams{UserID: identity.UserID(r.Context()), WorkspaceID: wid, ProjectID: pid, InstallationID: request.InstallationID, RepositoryID: selected.ID, FullName: selected.FullName, Branch: request.Branch, Private: selected.Private})
	if err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Repository connected.", Result: map[string]any{"full_name": selected.FullName, "branch": request.Branch, "private": selected.Private}})
}
func (h Handler) Disconnect(w http.ResponseWriter, r *http.Request) {
	wid, ok := number(w, r, "workspace")
	if !ok {
		return
	}
	pid, ok := number(w, r, "project")
	if !ok {
		return
	}
	if err := h.Repository.Disconnect(r.Context(), identity.UserID(r.Context()), wid, pid); err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Repository disconnected.", Result: map[string]bool{"disconnected": true}})
}
func (h Handler) Webhook(w http.ResponseWriter, r *http.Request) {
	if h.WebhookSecret == "" {
		fail(w, 503, "webhook_unconfigured", "GitHub webhook is not configured.")
		return
	}
	delivery := r.Header.Get("X-GitHub-Delivery")
	event := r.Header.Get("X-GitHub-Event")
	signature := r.Header.Get("X-Hub-Signature-256")
	if len(delivery) < 1 || len(delivery) > 120 || len(event) < 1 || len(event) > 100 || !strings.HasPrefix(signature, "sha256=") {
		fail(w, 400, "invalid_webhook", "Invalid webhook headers.")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		fail(w, 413, "webhook_too_large", "Webhook payload is too large.")
		return
	}
	mac := hmac.New(sha256.New, []byte(h.WebhookSecret))
	mac.Write(body)
	received, err := hex.DecodeString(strings.TrimPrefix(signature, "sha256="))
	if err != nil || !hmac.Equal(received, mac.Sum(nil)) {
		fail(w, 401, "invalid_signature", "Invalid webhook signature.")
		return
	}
	var payload struct {
		Action       string `json:"action"`
		Installation *struct {
			ID int64 `json:"id"`
		} `json:"installation"`
		RepositoriesRemoved []struct {
			ID int64 `json:"id"`
		} `json:"repositories_removed"`
		RepositoriesAdded []struct {
			ID int64 `json:"id"`
		} `json:"repositories_added"`
	}
	if json.Unmarshal(body, &payload) != nil {
		fail(w, 400, "invalid_json", "Invalid webhook payload.")
		return
	}
	var installationID *int64
	if payload.Installation != nil && payload.Installation.ID > 0 {
		installationID = &payload.Installation.ID
	}
	removed := make([]int64, 0, len(payload.RepositoriesRemoved))
	for _, item := range payload.RepositoriesRemoved {
		if item.ID > 0 {
			removed = append(removed, item.ID)
		}
	}
	if event == "installation_repositories" && payload.Action == "added" {
		for _, item := range payload.RepositoriesAdded {
			if item.ID > 0 {
				removed = append(removed, item.ID)
			}
		}
	}
	v := repository.WebhookEvent{DeliveryID: delivery, EventName: event, Action: payload.Action, InstallationID: installationID, RepositoryIDs: removed, Payload: body}
	inserted, err := h.Repository.RecordWebhook(r.Context(), v)
	if err != nil {
		problem(w, err)
		return
	}
	if err := h.Repository.ProcessWebhook(r.Context(), v); err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 202, httpapi.Response{Message: "Webhook accepted.", Result: map[string]bool{"duplicate": !inserted}})
}
func AppConfigFromEnv(client *Client, repo repository.Postgres) Handler {
	return Handler{Repository: repo, Provider: client, AppSlug: os.Getenv("GITHUB_APP_SLUG"), AppID: client.AppID, WebhookSecret: os.Getenv("GITHUB_WEBHOOK_SECRET"), Configured: client.Configured() && client.ClientID != "" && client.ClientSecret != ""}
}
func RedirectURL(workspaceID int64) string {
	return "/?github_connected=" + url.QueryEscape(strconv.FormatInt(workspaceID, 10)) + "#projects"
}
