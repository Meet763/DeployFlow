package servers_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"net/http/httptest"
	"os"
	"deployflow/backend/internal/identity"
	identityrepo "deployflow/backend/internal/identity/repository"
	"deployflow/backend/internal/platform/config"
	"deployflow/backend/internal/servers"
	repo "deployflow/backend/internal/servers/repository"
	workspacerepo "deployflow/backend/internal/workspaces/repository"
	"deployflow/backend/migrations"
	"strings"
	"testing"
)

func TestServerEnrollmentLifecycle(t *testing.T) {
	if err := config.LoadDotEnv("../../.env"); err != nil {
		t.Fatal(err)
	}
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL unavailable")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	var salt [8]byte
	rand.Read(salt[:])
	schema := "deployflow_phase4_" + hex.EncodeToString(salt[:])
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
	cfg, err := pgx.ParseConfig(url)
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
	pcfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	pcfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, pcfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var owner, other int64
	pool.QueryRow(ctx, "INSERT INTO identity_users(email,password_hash,status) VALUES('phase4-owner@example.invalid','x','active') RETURNING id").Scan(&owner)
	pool.QueryRow(ctx, "INSERT INTO identity_users(email,password_hash,status) VALUES('phase4-other@example.invalid','x','active') RETURNING id").Scan(&other)
	ws := workspacerepo.Postgres{Pool: pool}
	first, err := ws.Create(ctx, owner, "First")
	if err != nil {
		t.Fatal(err)
	}
	second, err := ws.Create(ctx, other, "Second")
	if err != nil {
		t.Fatal(err)
	}
	cookie := func(user int64) *http.Cookie {
		raw := make([]byte, 32)
		rand.Read(raw)
		hash := sha256.Sum256(raw)
		if _, err := pool.Exec(ctx, "INSERT INTO identity_sessions(user_id,token_hash,expires_at) VALUES($1,$2,now()+interval '1 hour')", user, hash[:]); err != nil {
			t.Fatal(err)
		}
		return &http.Cookie{Name: "deployflow_session", Value: base64.RawURLEncoding.EncodeToString(raw)}
	}
	ownerCookie := cookie(owner)
	otherCookie := cookie(other)
	handler := servers.Handler{Repository: repo.Postgres{Pool: pool}}
	auth := identity.Service{Credentials: identityrepo.Postgres{Pool: pool}}
	mux := http.NewServeMux()
	mux.Handle("POST /api/v1/workspaces/{workspace}/servers", auth.RequireUser(handler.Create))
	mux.Handle("GET /api/v1/workspaces/{workspace}/servers", auth.RequireUser(handler.List))
	mux.Handle("POST /api/v1/workspaces/{workspace}/servers/{server}/revoke", auth.RequireUser(handler.Revoke))
	mux.HandleFunc("POST /api/v1/agent/enroll", handler.Enroll)
	mux.HandleFunc("POST /api/v1/agent/heartbeat", handler.Heartbeat)
	mux.HandleFunc("GET /api/v1/agent/commands", handler.Commands)
	mux.HandleFunc("POST /api/v1/agent/rotate", handler.Rotate)
	call := func(method, path, body string, c *http.Cookie, bearer string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if c != nil {
			req.AddCookie(c)
		}
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		if method != "GET" {
			req.Header.Set("Origin", "http://example.com")
			req.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w
	}
	endpoint := fmt.Sprintf("/api/v1/workspaces/%d/servers", first.ID)
	if got := call("POST", endpoint, `{"name":"node"}`, otherCookie, "").Code; got != 403 {
		t.Fatalf("other workspace created server %d", got)
	}
	created := call("POST", endpoint, `{"name":"node"}`, ownerCookie, "")
	if created.Code != 201 {
		t.Fatalf("create %d %s", created.Code, created.Body.String())
	}
	var envelope struct {
		Result struct {
			ID         int64  `json:"server_id"`
			Code       string `json:"enrollment_code"`
			Credential string `json:"credential"`
		} `json:"result"`
	}
	json.Unmarshal(created.Body.Bytes(), &envelope)
	serverID := envelope.Result.ID
	code := envelope.Result.Code
	if got := call("GET", fmt.Sprintf("/api/v1/workspaces/%d/servers", second.ID), "", otherCookie, "").Body.String(); strings.Contains(got, "node") {
		t.Fatal("cross workspace server visible")
	}
	codeHash := sha256.Sum256([]byte(code))
	pool.Exec(ctx, "UPDATE server_enrollment_codes SET expires_at=now()-interval '1 second' WHERE code_hash=$1", codeHash[:])
	if got := call("POST", "/api/v1/agent/enroll", fmt.Sprintf(`{"code":%q}`, code), nil, "").Code; got != 401 {
		t.Fatalf("expired code accepted %d", got)
	}
	pool.Exec(ctx, "UPDATE server_enrollment_codes SET expires_at=now()+interval '5 minutes' WHERE code_hash=$1", codeHash[:])
	enrolled := call("POST", "/api/v1/agent/enroll", fmt.Sprintf(`{"code":%q}`, code), nil, "")
	if enrolled.Code != 200 {
		t.Fatalf("enroll %d %s", enrolled.Code, enrolled.Body.String())
	}
	json.Unmarshal(enrolled.Body.Bytes(), &envelope)
	credential := envelope.Result.Credential
	if credential == "" {
		t.Fatal("no credential")
	}
	if got := call("POST", "/api/v1/agent/enroll", fmt.Sprintf(`{"code":%q}`, code), nil, "").Code; got != 401 {
		t.Fatalf("replay accepted %d", got)
	}
	if got := call("POST", "/api/v1/agent/heartbeat", `{"capabilities":{"os":"linux","arch":"amd64"}}`, nil, credential).Code; got != 200 {
		t.Fatalf("heartbeat %d", got)
	}
	if got := call("GET", "/api/v1/agent/commands", "", nil, credential).Code; got != 200 {
		t.Fatalf("commands %d", got)
	}
	listed := call("GET", endpoint, "", ownerCookie, "")
	if !strings.Contains(listed.Body.String(), `"online":true`) {
		t.Fatalf("online status %s", listed.Body.String())
	}
	rotated := call("POST", "/api/v1/agent/rotate", "{}", nil, credential)
	if rotated.Code != 200 {
		t.Fatalf("rotate %d", rotated.Code)
	}
	json.Unmarshal(rotated.Body.Bytes(), &envelope)
	newCredential := envelope.Result.Credential
	if newCredential == credential || newCredential == "" {
		t.Fatal("rotation failed")
	}
	if got := call("GET", "/api/v1/agent/commands", "", nil, credential).Code; got != 401 {
		t.Fatalf("old credential accepted %d", got)
	}
	if got := call("GET", "/api/v1/agent/commands", "", nil, newCredential).Code; got != 200 {
		t.Fatalf("new credential rejected %d", got)
	}
	pool.Exec(ctx, "UPDATE servers SET last_seen_at=now()-interval '2 minutes' WHERE id=$1", serverID)
	listed = call("GET", endpoint, "", ownerCookie, "")
	if !strings.Contains(listed.Body.String(), `"status":"offline"`) {
		t.Fatalf("offline status %s", listed.Body.String())
	}
	revokePath := fmt.Sprintf("%s/%d/revoke", endpoint, serverID)
	if got := call("POST", revokePath, "{}", otherCookie, "").Code; got != 403 {
		t.Fatalf("other owner revoked %d", got)
	}
	if got := call("POST", revokePath, "{}", ownerCookie, "").Code; got != 200 {
		t.Fatalf("revoke %d", got)
	}
	if got := call("GET", "/api/v1/agent/commands", "", nil, newCredential).Code; got != 401 {
		t.Fatalf("revoked credential accepted %d", got)
	}
}
