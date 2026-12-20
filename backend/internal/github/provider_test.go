package github

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestGitHubProviderPaginationTokenRefreshAndOwnership(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tokenCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/app/installations/71":
			fmt.Fprint(w, `{"id":71,"app_id":11,"account":{"id":13,"login":"example"},"permissions":{"contents":"read"}}`)
		case r.URL.Path == "/app/installations/71/access_tokens":
			tokenCalls++
			fmt.Fprintf(w, `{"token":"fixture-token-%d","expires_at":%q}`, tokenCalls, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
		case r.URL.Path == "/installation/repositories":
			if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer fixture-token-") {
				t.Errorf("installation token missing")
			}
			if r.URL.Query().Get("page") == "1" {
				items := make([]map[string]any, 100)
				for i := range items {
					items[i] = map[string]any{"id": i + 1, "full_name": fmt.Sprintf("example/repo%d", i+1), "private": true, "default_branch": "main"}
				}
				json.NewEncoder(w).Encode(map[string]any{"repositories": items, "total_count": 101})
			} else {
				fmt.Fprint(w, `{"repositories":[{"id":101,"full_name":"example/repo101","private":true,"default_branch":"main"}],"total_count":101}`)
			}
		case r.URL.Path == "/repos/example/repo101/branches":
			fmt.Fprint(w, `[{"name":"main"},{"name":"release"}]`)
		case r.URL.Path == "/repos/public/demo":
			fmt.Fprint(w, `{"id":202,"full_name":"public/demo","private":false,"default_branch":"main"}`)
		case r.URL.Path == "/repos/private/demo":
			w.WriteHeader(403)
		case r.URL.Path == "/login/oauth/access_token":
			fmt.Fprint(w, `{"access_token":"user-fixture"}`)
		case r.URL.Path == "/user/installations":
			fmt.Fprint(w, `{"installations":[{"id":71}],"total_count":1}`)
		case r.URL.Path == "/user/installations/71/repositories":
			fmt.Fprint(w, `{"repositories":[{"id":101,"full_name":"example/repo101","private":true}],"total_count":1}`)
		default:
			t.Errorf("unexpected route %s", r.URL.String())
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	client := &Client{BaseURL: server.URL, OAuthURL: server.URL, HTTP: server.Client(), AppID: 11, ClientID: "client", ClientSecret: "secret", PrivateKey: key, tokens: map[int64]cachedToken{}}
	ctx := context.Background()
	installation, err := client.Installation(ctx, 71)
	if err != nil || installation.ID != 71 {
		t.Fatalf("installation: %+v %v", installation, err)
	}
	repos, err := client.InstallationRepos(ctx, 71)
	if err != nil || len(repos) != 101 {
		t.Fatalf("pagination: %d %v", len(repos), err)
	}
	if _, err = client.InstallationRepos(ctx, 71); err != nil || tokenCalls != 1 {
		t.Fatalf("token cache: %d %v", tokenCalls, err)
	}
	client.tokens[71] = cachedToken{"expired", time.Now().Add(-time.Minute)}
	if _, err = client.InstallationRepos(ctx, 71); err != nil || tokenCalls != 2 {
		t.Fatalf("token refresh: %d %v", tokenCalls, err)
	}
	branches, err := client.Branches(ctx, 71, "example/repo101")
	if err != nil || len(branches) != 2 {
		t.Fatalf("branches: %+v %v", branches, err)
	}
	repo, err := client.PublicRepo(ctx, "public/demo")
	if err != nil || repo.Private {
		t.Fatalf("public lookup: %+v %v", repo, err)
	}
	if _, err = client.PublicRepo(ctx, "private/demo"); err != ErrDenied {
		t.Fatalf("private public lookup: %v", err)
	}
	accessible, err := client.UserAccessibleRepos(ctx, "code", 71)
	if err != nil || len(accessible) != 1 || accessible[0].ID != 101 {
		t.Fatalf("user repository access: %v %v", accessible, err)
	}
	accessible, err = client.UserAccessibleRepos(ctx, "code", 72)
	if err != ErrDenied || accessible != nil {
		t.Fatalf("forged installation: %v %v", accessible, err)
	}
}
