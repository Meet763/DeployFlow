package projects_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"deployflow/backend/internal/identity"
	identityrepo "deployflow/backend/internal/identity/repository"
	"deployflow/backend/internal/platform/config"
	projecthandlers "deployflow/backend/internal/projects"
	projectrepo "deployflow/backend/internal/projects/repository"
	workspacehandlers "deployflow/backend/internal/workspaces"
	workspacerepo "deployflow/backend/internal/workspaces/repository"
	"deployflow/backend/migrations"
)

func TestWorkspaceIsolationAndPersistence(t *testing.T) {
	if err := config.LoadDotEnv("../../.env"); err != nil {
		t.Fatal(err)
	}
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not configured")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		t.Fatal(err)
	}
	schema := "deployflow_test_" + hex.EncodeToString(suffix[:])
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")

	connConfig, err := pgx.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	connConfig.RuntimeParams["search_path"] = schema
	conn, err := pgx.ConnectConfig(ctx, connConfig)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrations.Apply(ctx, conn); err != nil {
		t.Fatal(err)
	}
	conn.Close(ctx)
	poolConfig, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	poolConfig.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	var first, second int64
	if err := pool.QueryRow(ctx, "INSERT INTO identity_users(email,password_hash,status) VALUES('first@example.invalid','test','active') RETURNING id").Scan(&first); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO identity_users(email,password_hash,status) VALUES('second@example.invalid','test','active') RETURNING id").Scan(&second); err != nil {
		t.Fatal(err)
	}
	workspaces := workspacerepo.Postgres{Pool: pool}
	projects := projectrepo.Postgres{Pool: pool}
	workspace, err := workspaces.Create(ctx, first, "First workspace")
	if err != nil {
		t.Fatal(err)
	}
	secondWorkspace, err := workspaces.Create(ctx, second, "Second workspace")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := projects.List(ctx, first, secondWorkspace.ID); !errors.Is(err, projectrepo.ErrForbidden) {
		t.Fatalf("first account can read second workspace: %v", err)
	}
	if _, err := projects.List(ctx, second, workspace.ID); !errors.Is(err, projectrepo.ErrForbidden) {
		t.Fatalf("second account can read first account's workspace: %v", err)
	}
	project, err := projects.Create(ctx, projectrepo.CreateParams{UserID: first, WorkspaceID: workspace.ID, Name: "Shop"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := projects.RenameProject(ctx, projectrepo.CreateParams{UserID: second, WorkspaceID: workspace.ID, Name: "Stolen"}, project.ID); !errors.Is(err, projectrepo.ErrForbidden) {
		t.Fatalf("second account renamed a project: %v", err)
	}
	if _, err := projects.RenameProject(ctx, projectrepo.CreateParams{UserID: first, WorkspaceID: workspace.ID, Name: "Shop updated"}, project.ID); err != nil {
		t.Fatal(err)
	}
	environments, err := projects.ListEnvironments(ctx, first, workspace.ID, project.ID)
	if err != nil || len(environments) != 1 || environments[0].Name != "staging" {
		t.Fatalf("staging environment missing: %v %v", environments, err)
	}
	if _, err := projects.ListEnvironments(ctx, second, workspace.ID, project.ID); !errors.Is(err, projectrepo.ErrForbidden) {
		t.Fatalf("second account can read environments: %v", err)
	}
	if _, err := workspaces.AddMember(ctx, first, workspace.ID, "second@example.invalid", "member"); err != nil {
		t.Fatal(err)
	}
	if _, err := projects.Create(ctx, projectrepo.CreateParams{UserID: second, WorkspaceID: workspace.ID, Name: "Forbidden"}); !errors.Is(err, projectrepo.ErrForbidden) {
		t.Fatalf("member created a project: %v", err)
	}
	if err := workspaces.RemoveMember(ctx, second, workspace.ID, first); !errors.Is(err, workspacerepo.ErrForbidden) {
		t.Fatalf("member removed owner: %v", err)
	}
	service := identity.Service{Credentials: identityrepo.Postgres{Pool: pool}}
	handler := projecthandlers.Handler{Repository: projects}
	memberHandler := workspacehandlers.Handler{Repository: workspaces}
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/workspaces/{workspace}/projects", service.RequireUser(handler.List))
	mux.Handle("GET /api/v1/workspaces/{workspace}/members", service.RequireUser(memberHandler.ListMembers))
	route := "/api/v1/workspaces/" + strconv.FormatInt(workspace.ID, 10) + "/projects"
	ownerToken := make([]byte, 32)
	if _, err := rand.Read(ownerToken); err != nil {
		t.Fatal(err)
	}
	ownerHash := sha256.Sum256(ownerToken)
	if _, err := pool.Exec(ctx, "INSERT INTO identity_sessions(user_id,token_hash,expires_at) VALUES($1,$2,now()+interval '1 hour')", first, ownerHash[:]); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, route, nil)
	request.AddCookie(&http.Cookie{Name: "deployflow_session", Value: base64.RawURLEncoding.EncodeToString(ownerToken)})
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("owner project route returned %d: %s", response.Code, response.Body.String())
	}
	request = httptest.NewRequest(http.MethodGet, route, nil)
	response = httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous project route returned %d", response.Code)
	}
	secondToken := make([]byte, 32)
	if _, err := rand.Read(secondToken); err != nil {
		t.Fatal(err)
	}
	secondHash := sha256.Sum256(secondToken)
	if _, err := pool.Exec(ctx, "INSERT INTO identity_sessions(user_id,token_hash,expires_at) VALUES($1,$2,now()+interval '1 hour')", second, secondHash[:]); err != nil {
		t.Fatal(err)
	}
	request = httptest.NewRequest(http.MethodGet, route, nil)
	request.AddCookie(&http.Cookie{Name: "deployflow_session", Value: base64.RawURLEncoding.EncodeToString(secondToken)})
	response = httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("member project route returned %d", response.Code)
	}
	otherRoute := "/api/v1/workspaces/" + strconv.FormatInt(secondWorkspace.ID, 10) + "/projects"
	request = httptest.NewRequest(http.MethodGet, otherRoute, nil)
	request.AddCookie(&http.Cookie{Name: "deployflow_session", Value: base64.RawURLEncoding.EncodeToString(ownerToken)})
	response = httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("cross-workspace project route returned %d", response.Code)
	}
	membersRoute := "/api/v1/workspaces/" + strconv.FormatInt(workspace.ID, 10) + "/members"
	request = httptest.NewRequest(http.MethodGet, membersRoute, nil)
	request.AddCookie(&http.Cookie{Name: "deployflow_session", Value: base64.RawURLEncoding.EncodeToString(ownerToken)})
	response = httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("owner member route returned %d", response.Code)
	}
	pool.Close()
	reopened, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	persisted, err := (projectrepo.Postgres{Pool: reopened}).List(ctx, first, workspace.ID)
	if err != nil || len(persisted) != 1 || persisted[0].Name != "Shop updated" {
		t.Fatalf("project did not survive pool restart: %v %v", persisted, err)
	}
}
