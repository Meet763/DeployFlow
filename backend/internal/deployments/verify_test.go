package deployments

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestBuildEvidenceVerification(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	digest := "sha256:" + strings.Repeat("a", 64)
	sha := strings.Repeat("b", 40)
	status := "completed"
	conclusion := "success"
	registryDigest := digest
	registryRevision := sha
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/.well-known/jwks":
			n := base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes())
			e := base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.PublicKey.E)).Bytes())
			_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]any{"kid": "key1", "kty": "RSA", "alg": "RS256", "n": n, "e": e}}})
		case strings.HasPrefix(r.URL.Path, "/repos/"):
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 301, "workflow_id": 201, "run_attempt": 1, "head_sha": sha, "head_branch": "main", "event": "push", "path": ".github/workflows/deployflow-release.yml@main", "status": status, "conclusion": conclusion, "repository": map[string]any{"id": 101}})
		case strings.HasPrefix(r.URL.Path, "/v2/"):
			w.Header().Set("Docker-Content-Digest", registryDigest)
			if r.Method == "GET" {
				_ = json.NewEncoder(w).Encode(map[string]any{"mediaType": "application/vnd.oci.image.manifest.v1+json", "annotations": map[string]string{"org.opencontainers.image.revision": registryRevision}})
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	claims := map[string]any{"iss": "https://token.actions.githubusercontent.com", "aud": "deployflow:project:7", "repository": "owner/app", "repository_id": "101", "ref": "refs/heads/main", "sha": sha, "run_id": "301", "run_attempt": "1", "workflow_ref": "owner/app/.github/workflows/deployflow-release.yml@refs/heads/main", "exp": time.Now().Add(4 * time.Minute).Unix(), "nbf": time.Now().Add(-time.Minute).Unix(), "iat": time.Now().Unix()}
	sign := func(claims map[string]any) string {
		t.Helper()
		h, _ := json.Marshal(map[string]string{"alg": "RS256", "kid": "key1"})
		p, _ := json.Marshal(claims)
		first := base64.RawURLEncoding.EncodeToString(h) + "." + base64.RawURLEncoding.EncodeToString(p)
		hash := sha256.Sum256([]byte(first))
		sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, hash[:])
		if err != nil {
			t.Fatal(err)
		}
		return first + "." + base64.RawURLEncoding.EncodeToString(sig)
	}
	evidence := BuildEvidence{ProjectID: 7, RepositoryID: 101, WorkflowID: 201, RunID: 301, RunAttempt: 1, FullName: "owner/app", Branch: "main", CommitSHA: sha, ImageRepository: "ghcr.io/owner/app", ImageDigest: digest, OIDCToken: sign(claims)}
	verifier := Verifier{GitHubAPI: srv.URL, OIDCJWKS: srv.URL + "/.well-known/jwks", RegistryURL: srv.URL}
	if err := verifier.Verify(context.Background(), evidence); err != nil {
		t.Fatalf("valid build: %v", err)
	}
	status = "in_progress"
	if err := verifier.Verify(context.Background(), evidence); !errors.Is(err, ErrPending) {
		t.Fatalf("pending workflow: %v", err)
	}
	status = "completed"
	conclusion = "failure"
	if err := verifier.Verify(context.Background(), evidence); !errors.Is(err, ErrUnverified) {
		t.Fatalf("failed workflow: %v", err)
	}
	conclusion = "success"
	registryDigest = "sha256:" + strings.Repeat("c", 64)
	if err := verifier.VerifySubmission(context.Background(), evidence); !errors.Is(err, ErrUnverified) {
		t.Fatalf("wrong registry digest: %v", err)
	}
	registryDigest = digest
	registryRevision = strings.Repeat("c", 40)
	if err := verifier.VerifySubmission(context.Background(), evidence); !errors.Is(err, ErrUnverified) {
		t.Fatalf("wrong image revision: %v", err)
	}
	registryRevision = sha
	wrongWorkflow := make(map[string]any)
	for k, v := range claims {
		wrongWorkflow[k] = v
	}
	wrongWorkflow["workflow_ref"] = "owner/app/.github/workflows/other.yml@refs/heads/main"
	changedWorkflow := evidence
	changedWorkflow.OIDCToken = sign(wrongWorkflow)
	if err := verifier.VerifySubmission(context.Background(), changedWorkflow); !errors.Is(err, ErrUnverified) {
		t.Fatalf("untrusted workflow: %v", err)
	}
	changed := evidence
	changed.RunID = 302
	if err := verifier.VerifySubmission(context.Background(), changed); !errors.Is(err, ErrUnverified) {
		t.Fatalf("run mismatch: %v", err)
	}
	expired := make(map[string]any)
	for k, v := range claims {
		expired[k] = v
	}
	expired["exp"] = time.Now().Add(-time.Minute).Unix()
	changed = evidence
	changed.OIDCToken = sign(expired)
	if err := verifier.VerifySubmission(context.Background(), changed); !errors.Is(err, ErrUnverified) {
		t.Fatalf("expired token: %v", err)
	}
	forged := evidence
	forged.OIDCToken = forged.OIDCToken[:len(forged.OIDCToken)-2] + strconv.Itoa(9)
	if err := verifier.VerifySubmission(context.Background(), forged); !errors.Is(err, ErrUnverified) {
		t.Fatalf("forged token: %v", err)
	}
}
