package github_test

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	gh "deployflow/backend/internal/github"
	ghrepo "deployflow/backend/internal/github/repository"
	"deployflow/backend/internal/identity"
	identityrepo "deployflow/backend/internal/identity/repository"
	"deployflow/backend/internal/platform/config"
	projectrepo "deployflow/backend/internal/projects/repository"
	workspacerepo "deployflow/backend/internal/workspaces/repository"
	"deployflow/backend/migrations"
)

type fixtureProvider struct {
	deny  bool
	owner bool
}

func (f *fixtureProvider) PublicRepo(_ context.Context, name string) (gh.Repo, error) {
	if name == "public/demo" {
		return gh.Repo{ID: 10, FullName: name, DefaultBranch: "main"}, nil
	}
	return gh.Repo{}, gh.ErrMissing
}
func (f *fixtureProvider) Installation(_ context.Context, id int64) (gh.Installation, error) {
	if f.deny {
		return gh.Installation{}, gh.ErrDenied
	}
	v := gh.Installation{ID: id, AppID: 99}
	v.Account.ID = 21
	v.Account.Login = "fixture"
	return v, nil
}
func (f *fixtureProvider) InstallationRepos(_ context.Context, id int64) ([]gh.Repo, error) {
	if f.deny {
		return nil, gh.ErrDenied
	}
	return []gh.Repo{{ID: 20, FullName: "fixture/private", Private: true, DefaultBranch: "main"}, {ID: 21, FullName: "fixture/other-private", Private: true, DefaultBranch: "main"}}, nil
}
func (f *fixtureProvider) Branches(_ context.Context, id int64, name string) ([]gh.Branch, error) {
	if f.deny {
		return nil, gh.ErrDenied
	}
	return []gh.Branch{{Name: "main"}}, nil
}
func (f *fixtureProvider) UserAccessibleRepos(_ context.Context, _ string, id int64) ([]gh.Repo, error) {
	if f.owner && id == 77 {
		return []gh.Repo{{ID: 20, FullName: "fixture/private", Private: true}}, nil
	}
	return nil, gh.ErrDenied
}

func TestWorkspaceBindingCallbackAndWebhooks(t *testing.T) {
	if err := config.LoadDotEnv("../../.env"); err != nil {
		t.Fatal(err)
	}
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Skip("DATABASE_URL is not configured")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	var salt [8]byte
	if _, err := rand.Read(salt[:]); err != nil {
		t.Fatal(err)
	}
	schema := "deployflow_github_test_" + hex.EncodeToString(salt[:])
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
	cfg, err := pgx.ParseConfig(databaseURL)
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
	pcfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	pcfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, pcfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var user, other int64
	for _, item := range []struct {
		email string
		id    *int64
	}{{"owner@example.invalid", &user}, {"other@example.invalid", &other}} {
		if err := pool.QueryRow(ctx, "INSERT INTO identity_users(email,password_hash,status) VALUES($1,'test','active') RETURNING id", item.email).Scan(item.id); err != nil {
			t.Fatal(err)
		}
	}
	ws := workspacerepo.Postgres{Pool: pool}
	first, err := ws.Create(ctx, user, "First")
	if err != nil {
		t.Fatal(err)
	}
	second, err := ws.Create(ctx, other, "Second")
	if err != nil {
		t.Fatal(err)
	}
	pr := projectrepo.Postgres{Pool: pool}
	project, err := pr.Create(ctx, projectrepo.CreateParams{UserID: user, WorkspaceID: first.ID, Name: "App"})
	if err != nil {
		t.Fatal(err)
	}
	provider := &fixtureProvider{owner: true}
	repo := ghrepo.Postgres{Pool: pool}
	handler := gh.Handler{Repository: repo, Provider: provider, AppSlug: "deployflow-fixture", AppID: 99, WebhookSecret: "fixture-secret", Configured: true}
	auth := identity.Service{Credentials: identityrepo.Postgres{Pool: pool}}
	mux := http.NewServeMux()
	mux.Handle("POST /api/v1/workspaces/{workspace}/github/setup", auth.RequireUser(handler.BeginSetup))
	mux.Handle("GET /api/v1/github/callback", auth.RequireUser(handler.Callback))
	mux.Handle("GET /api/v1/workspaces/{workspace}/github/installations", auth.RequireUser(handler.Installations))
	mux.Handle("GET /api/v1/workspaces/{workspace}/github/installations/{installation}/repositories", auth.RequireUser(handler.InstallationRepos))
	mux.Handle("PUT /api/v1/workspaces/{workspace}/projects/{project}/github", auth.RequireUser(handler.SelectRepository))
	mux.Handle("GET /api/v1/workspaces/{workspace}/projects/{project}/github", auth.RequireUser(handler.GetConnection))
	mux.HandleFunc("POST /api/v1/github/webhook", handler.Webhook)
	cookie := func(userID int64) *http.Cookie {
		raw := make([]byte, 32)
		rand.Read(raw)
		hash := sha256.Sum256(raw)
		if _, err := pool.Exec(ctx, "INSERT INTO identity_sessions(user_id,token_hash,expires_at) VALUES($1,$2,now()+interval '1 hour')", userID, hash[:]); err != nil {
			t.Fatal(err)
		}
		return &http.Cookie{Name: "deployflow_session", Value: base64.RawURLEncoding.EncodeToString(raw)}
	}
	ownerCookie := cookie(user)
	otherCookie := cookie(other)
	call := func(method, path, body string, c *http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, path, strings.NewReader(body))
		if c != nil {
			request.AddCookie(c)
		}
		if method != "GET" {
			request.Header.Set("Origin", "http://example.com")
			request.Header.Set("Content-Type", "application/json")
		}
		for key, value := range headers {
			request.Header.Set(key, value)
		}
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, request)
		return response
	}
	setupPath := fmt.Sprintf("/api/v1/workspaces/%d/github/setup", first.ID)
	if got := call("POST", setupPath, "{}", otherCookie, nil).Code; got != 403 {
		t.Fatalf("cross workspace setup: %d", got)
	}
	setup := call("POST", setupPath, "{}", ownerCookie, nil)
	if setup.Code != 200 {
		t.Fatalf("setup: %d %s", setup.Code, setup.Body.String())
	}
	var envelope struct {
		Result struct {
			URL string `json:"url"`
		} `json:"result"`
	}
	json.Unmarshal(setup.Body.Bytes(), &envelope)
	installURL, err := url.Parse(envelope.Result.URL)
	if err != nil {
		t.Fatal(err)
	}
	state := installURL.Query().Get("state")
	if len(state) != 64 {
		t.Fatal("missing state")
	}
	forged := call("GET", "/api/v1/github/callback?state="+state+"&code=fixture&installation_id=78", "", ownerCookie, nil)
	if forged.Code != 403 {
		t.Fatalf("forged callback: %d", forged.Code)
	}
	setup = call("POST", setupPath, "{}", ownerCookie, nil)
	json.Unmarshal(setup.Body.Bytes(), &envelope)
	installURL, _ = url.Parse(envelope.Result.URL)
	state = installURL.Query().Get("state")
	callback := call("GET", "/api/v1/github/callback?state="+state+"&code=fixture&installation_id=77", "", ownerCookie, nil)
	if callback.Code != 303 {
		t.Fatalf("callback: %d %s", callback.Code, callback.Body.String())
	}
	if got := call("GET", "/api/v1/github/callback?state="+state+"&code=fixture&installation_id=77", "", ownerCookie, nil).Code; got != 403 {
		t.Fatalf("callback replay: %d", got)
	}
	if got := call("GET", fmt.Sprintf("/api/v1/workspaces/%d/github/installations/77/repositories", second.ID), "", otherCookie, nil).Code; got != 403 {
		t.Fatalf("other workspace installation access: %d", got)
	}
	projectPath := fmt.Sprintf("/api/v1/workspaces/%d/projects/%d/github", first.ID, project.ID)
	if got := call("PUT", projectPath, `{"installation_id":77,"full_name":"fixture/private","branch":"main"}`, otherCookie, nil).Code; got != 403 {
		t.Fatalf("cross workspace bind: %d", got)
	}
	if got := call("PUT", projectPath, `{"installation_id":77,"full_name":"fixture/private","branch":"main"}`, ownerCookie, nil).Code; got != 200 {
		t.Fatalf("private bind: %d", got)
	}
	if got := call("PUT", projectPath, `{"installation_id":77,"full_name":"fixture/other-private","branch":"main"}`, ownerCookie, nil).Code; got != 403 {
		t.Fatalf("unauthorized repository bind: %d", got)
	}
	provider.deny = true
	if got := call("GET", fmt.Sprintf("/api/v1/workspaces/%d/github/installations/77/repositories", first.ID), "", ownerCookie, nil).Code; got != 403 {
		t.Fatalf("denied installation: %d", got)
	}
	provider.deny = false
	webhook := func(delivery, event, payload string, signature bool) *httptest.ResponseRecorder {
		mac := hmac.New(sha256.New, []byte("fixture-secret"))
		mac.Write([]byte(payload))
		sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
		if !signature {
			sig = "sha256=0000"
		}
		return call("POST", "/api/v1/github/webhook", payload, nil, map[string]string{"X-GitHub-Delivery": delivery, "X-GitHub-Event": event, "X-Hub-Signature-256": sig})
	}
	removed := `{"action":"removed","installation":{"id":77},"repositories_removed":[{"id":20}]}`
	if got := webhook("delivery-one", "installation_repositories", removed, false).Code; got != 401 {
		t.Fatalf("bad signature: %d", got)
	}
	if got := webhook("delivery-one", "installation_repositories", removed, true).Code; got != 202 {
		t.Fatalf("removed webhook: %d", got)
	}
	if got := webhook("delivery-one", "installation_repositories", removed, true).Code; got != 202 {
		t.Fatalf("duplicate webhook: %d", got)
	}
	var deliveries int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM github_webhook_deliveries").Scan(&deliveries); err != nil || deliveries != 1 {
		t.Fatalf("dedupe: %d %v", deliveries, err)
	}
	connection, err := repo.Connection(ctx, user, first.ID, project.ID)
	if err != nil || connection.Status != "denied" {
		t.Fatalf("removed access state: %+v %v", connection, err)
	}
	added := `{"action":"added","installation":{"id":77},"repositories_added":[{"id":20}]}`
	if got := webhook("delivery-added", "installation_repositories", added, true).Code; got != 202 {
		t.Fatalf("added webhook: %d", got)
	}
	connection, err = repo.Connection(ctx, user, first.ID, project.ID)
	if err != nil || connection.Status != "active" {
		t.Fatalf("added access state: %+v %v", connection, err)
	}
	deleted := `{"action":"deleted","installation":{"id":77}}`
	if got := webhook("delivery-two", "installation", deleted, true).Code; got != 202 {
		t.Fatalf("deleted webhook: %d", got)
	}
	connection, err = repo.Connection(ctx, user, first.ID, project.ID)
	if err != nil || connection.Status != "revoked" {
		t.Fatalf("revoked state: %+v %v", connection, err)
	}
	if err := repo.BindInstallation(ctx, ghrepo.BindInstallationParams{UserID: other, WorkspaceID: second.ID, InstallationID: 77, AccountID: 21, AccountLogin: "fixture", RepositoryIDs: []int64{20}}); !errors.Is(err, ghrepo.ErrConflict) {
		t.Fatalf("installation moved workspaces: %v", err)
	}
	if got := call("PUT", projectPath, `{"installation_id":0,"full_name":"public/demo","branch":"main"}`, ownerCookie, nil).Code; got != 200 {
		t.Fatalf("public bind: %d", got)
	}
	connection, err = repo.Connection(ctx, user, first.ID, project.ID)
	if err != nil || connection.Private || connection.FullName != "public/demo" {
		t.Fatalf("public connection: %+v %v", connection, err)
	}
}
