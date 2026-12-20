package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"deployflow/backend/internal/deployments"
	deploymentrepository "deployflow/backend/internal/deployments/repository"
	"deployflow/backend/internal/github"
	githubrepository "deployflow/backend/internal/github/repository"
	"deployflow/backend/internal/identity"
	"deployflow/backend/internal/identity/repository"
	"deployflow/backend/internal/operations"
	operationrepository "deployflow/backend/internal/operations/repository"
	"deployflow/backend/internal/platform/config"
	"deployflow/backend/internal/platform/httpapi"
	"deployflow/backend/internal/projects"
	projectrepository "deployflow/backend/internal/projects/repository"
	"deployflow/backend/internal/servers"
	serverrepository "deployflow/backend/internal/servers/repository"
	"deployflow/backend/internal/workspaces"
	workspacerepository "deployflow/backend/internal/workspaces/repository"
)

func run(ctx context.Context) error {
	if err := config.LoadDotEnv(".env"); err != nil {
		return errors.New("unable to read .env")
	}
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return errors.New("DATABASE_URL is required")
	}
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return errors.New("invalid database configuration")
	}
	defer pool.Close()
	ping, cancel := context.WithTimeout(ctx, 5*time.Second)
	err = pool.Ping(ping)
	cancel()
	if err != nil {
		return errors.New("database unavailable")
	}
	users := repository.Postgres{Pool: pool}
	operationRepo := operationrepository.Postgres{Pool: pool}
	service := identity.Service{Users: users, Credentials: users, WorkspaceAvailable: operationRepo.WorkspaceActive}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := pool.Ping(ctx); err != nil {
			httpapi.Fail(w, 503, httpapi.Failure{Code: "database_unavailable", Message: "Database unavailable."})
			return
		}
		httpapi.Write(w, 200, httpapi.Response{Message: "Ready.", Result: map[string]bool{"ready": true}})
	})
	mux.Handle("POST /api/v1/auth/signup", httpapi.LimitRequests(http.HandlerFunc(service.HandleSignup), 10, time.Minute))
	mux.Handle("POST /api/v1/auth/login", httpapi.LimitRequests(http.HandlerFunc(service.HandleLogin), 10, time.Minute))
	mux.HandleFunc("GET /api/v1/me", service.HandleMe)
	mux.HandleFunc("POST /api/v1/auth/logout", service.HandleLogout)
	workspaceHandler := workspaces.Handler{Repository: workspacerepository.Postgres{Pool: pool}}
	mux.Handle("GET /api/v1/workspaces", service.RequireUser(workspaceHandler.List))
	mux.Handle("POST /api/v1/workspaces", service.RequireUser(workspaceHandler.Create))
	mux.Handle("GET /api/v1/workspaces/{workspace}/members", service.RequireUser(workspaceHandler.ListMembers))
	mux.Handle("POST /api/v1/workspaces/{workspace}/members", service.RequireUser(workspaceHandler.AddMember))
	mux.Handle("DELETE /api/v1/workspaces/{workspace}/members/{user}", service.RequireUser(workspaceHandler.RemoveMember))
	projectHandler := projects.Handler{Repository: projectrepository.Postgres{Pool: pool}}
	mux.Handle("GET /api/v1/workspaces/{workspace}/projects", service.RequireUser(projectHandler.List))
	mux.Handle("POST /api/v1/workspaces/{workspace}/projects", service.RequireUser(projectHandler.Create))
	mux.Handle("PATCH /api/v1/workspaces/{workspace}/projects/{project}", service.RequireUser(projectHandler.RenameProject))
	mux.Handle("GET /api/v1/workspaces/{workspace}/projects/{project}/environments", service.RequireUser(projectHandler.ListEnvironments))
	mux.Handle("POST /api/v1/workspaces/{workspace}/projects/{project}/environments", service.RequireUser(projectHandler.CreateEnvironment))
	mux.Handle("PATCH /api/v1/workspaces/{workspace}/projects/{project}/environments/{environment}", service.RequireUser(projectHandler.RenameEnvironment))
	githubClient, err := github.NewClientFromEnv()
	if err != nil {
		return err
	}
	githubHandler := github.AppConfigFromEnv(githubClient, githubrepository.Postgres{Pool: pool})
	mux.Handle("GET /api/v1/github/public-repository", service.RequireUser(githubHandler.PublicLookup))
	mux.Handle("POST /api/v1/workspaces/{workspace}/github/setup", service.RequireUser(githubHandler.BeginSetup))
	mux.Handle("GET /api/v1/github/callback", service.RequireUser(githubHandler.Callback))
	mux.Handle("GET /api/v1/workspaces/{workspace}/github/installations", service.RequireUser(githubHandler.Installations))
	mux.Handle("GET /api/v1/workspaces/{workspace}/github/installations/{installation}/repositories", service.RequireUser(githubHandler.InstallationRepos))
	mux.Handle("GET /api/v1/workspaces/{workspace}/projects/{project}/github/branches", service.RequireUser(githubHandler.Branches))
	mux.Handle("GET /api/v1/workspaces/{workspace}/projects/{project}/github", service.RequireUser(githubHandler.GetConnection))
	mux.Handle("PUT /api/v1/workspaces/{workspace}/projects/{project}/github", service.RequireUser(githubHandler.SelectRepository))
	mux.Handle("DELETE /api/v1/workspaces/{workspace}/projects/{project}/github", service.RequireUser(githubHandler.Disconnect))
	mux.HandleFunc("POST /api/v1/github/webhook", githubHandler.Webhook)
	serverHandler := servers.Handler{Repository: serverrepository.Postgres{Pool: pool}}
	mux.Handle("GET /api/v1/workspaces/{workspace}/servers", service.RequireUser(serverHandler.List))
	mux.Handle("POST /api/v1/workspaces/{workspace}/servers", service.RequireUser(serverHandler.Create))
	mux.Handle("POST /api/v1/workspaces/{workspace}/servers/{server}/enrollment-code", service.RequireUser(serverHandler.IssueCode))
	mux.Handle("POST /api/v1/workspaces/{workspace}/servers/{server}/revoke", service.RequireUser(serverHandler.Revoke))
	mux.HandleFunc("POST /api/v1/agent/enroll", serverHandler.Enroll)
	mux.HandleFunc("POST /api/v1/agent/heartbeat", serverHandler.Heartbeat)
	deploymentRepo := deploymentrepository.Postgres{Pool: pool}
	deploymentVerifier := deployments.Verifier{InstallationToken: githubClient.InstallationToken, RegistryUser: os.Getenv("REGISTRY_USER"), RegistryToken: os.Getenv("REGISTRY_TOKEN")}
	deploymentHandler := deployments.Handler{Repository: deploymentRepo, Servers: serverrepository.Postgres{Pool: pool}, Verifier: deploymentVerifier}
	mux.Handle("POST /api/v1/workspaces/{workspace}/projects/{project}/builds", httpapi.LimitRequests(http.HandlerFunc(deploymentHandler.SubmitBuild), 30, time.Minute))
	mux.Handle("GET /api/v1/workspaces/{workspace}/projects/{project}/builds/{submission}", service.RequireUser(deploymentHandler.BuildStatus))
	mux.Handle("GET /api/v1/workspaces/{workspace}/projects/{project}/releases", service.RequireUser(deploymentHandler.Releases))
	mux.Handle("PUT /api/v1/workspaces/{workspace}/projects/{project}/environments/{environment}/target", service.RequireUser(deploymentHandler.Configure))
	mux.Handle("GET /api/v1/workspaces/{workspace}/projects/{project}/environments/{environment}/target", service.RequireUser(deploymentHandler.Target))
	mux.Handle("POST /api/v1/workspaces/{workspace}/projects/{project}/environments/{environment}/deployments", service.RequireUser(deploymentHandler.Request))
	mux.Handle("GET /api/v1/workspaces/{workspace}/projects/{project}/environments/{environment}/deployments", service.RequireUser(deploymentHandler.Jobs))
	mux.Handle("GET /api/v1/workspaces/{workspace}/projects/{project}/environments/{environment}/deployments/{job}/events", service.RequireUser(deploymentHandler.Events))
	mux.HandleFunc("GET /api/v1/agent/commands", deploymentHandler.Commands)
	mux.HandleFunc("GET /api/v1/agent/targets", deploymentHandler.Targets)
	mux.HandleFunc("POST /api/v1/agent/jobs/{job}/report", deploymentHandler.Report)
	mux.HandleFunc("POST /api/v1/agent/rotate", serverHandler.Rotate)
	operationHandler := operations.Handler{Repository: operationRepo, Servers: serverrepository.Postgres{Pool: pool}}
	mux.Handle("GET /api/v1/workspaces/{workspace}/file-roots", service.RequireUser(operationHandler.FileRoots))
	mux.Handle("POST /api/v1/workspaces/{workspace}/file-roots", service.RequireUser(operationHandler.RegisterFileRoot))
	mux.Handle("POST /api/v1/workspaces/{workspace}/file-roots/{resource}/operations", service.RequireUser(operationHandler.FileJob))
	mux.Handle("GET /api/v1/workspaces/{workspace}/databases", service.RequireUser(operationHandler.Databases))
	mux.Handle("POST /api/v1/workspaces/{workspace}/databases", service.RequireUser(operationHandler.RegisterDatabase))
	mux.Handle("PUT /api/v1/workspaces/{workspace}/databases/{resource}/policy", service.RequireUser(operationHandler.SetPolicy))
	mux.Handle("POST /api/v1/workspaces/{workspace}/databases/{resource}/operations", service.RequireUser(operationHandler.DatabaseJob))
	mux.Handle("GET /api/v1/workspaces/{workspace}/operations", service.RequireUser(operationHandler.Jobs))
	mux.Handle("GET /api/v1/workspaces/{workspace}/operations/{job}", service.RequireUser(operationHandler.Job))
	mux.Handle("GET /api/v1/workspaces/{workspace}/settings", service.RequireUser(operationHandler.Settings))
	mux.Handle("PUT /api/v1/workspaces/{workspace}/settings", service.RequireUser(operationHandler.UpdateSettings))
	mux.Handle("GET /api/v1/workspaces/{workspace}/credential-references", service.RequireUser(operationHandler.Credentials))
	mux.Handle("POST /api/v1/workspaces/{workspace}/credential-references", service.RequireUser(operationHandler.AddCredential))
	mux.Handle("POST /api/v1/workspaces/{workspace}/credential-references/{credential}/revoke", service.RequireUser(operationHandler.RevokeCredential))
	mux.Handle("GET /api/v1/workspaces/{workspace}/audit", service.RequireUser(operationHandler.Audit))
	mux.Handle("GET /api/v1/admin/me", service.RequireUser(operationHandler.PlatformMe))
	mux.Handle("GET /api/v1/admin/users", service.RequireUser(operationHandler.PlatformUsers))
	mux.Handle("GET /api/v1/admin/workspaces", service.RequireUser(operationHandler.PlatformWorkspaces))
	mux.Handle("GET /api/v1/admin/health", service.RequireUser(operationHandler.PlatformHealth))
	mux.Handle("PATCH /api/v1/admin/users/{user}", service.RequireUser(operationHandler.SetUserStatus))
	mux.Handle("PATCH /api/v1/admin/workspaces/{workspace}", service.RequireUser(operationHandler.SetWorkspaceStatus))
	mux.HandleFunc("GET /api/v1/agent/operations/commands", operationHandler.Commands)
	mux.HandleFunc("POST /api/v1/agent/operations/{job}/report", operationHandler.Report)
	if dist := os.Getenv("WEB_DIST_DIR"); dist != "" {
		if _, err := os.Stat(dist + string(os.PathSeparator) + "index.html"); err != nil {
			return errors.New("WEB_DIST_DIR must contain index.html")
		}
		mux.Handle("/", httpapi.Frontend(dist))
	}
	go (deployments.Reconciler{Repository: deploymentRepo, Verifier: deploymentVerifier}).Run(ctx)
	go (operations.Scheduler{Repository: operationRepo}).Run(ctx)
	addr := os.Getenv("API_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	server := http.Server{Addr: addr, Handler: mux, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: time.Minute}
	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe() }()
	select {
	case err := <-done:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}
