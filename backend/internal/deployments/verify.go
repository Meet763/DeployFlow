package deployments

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var ErrUnverified = errors.New("build evidence could not be verified")
var ErrPending = errors.New("workflow run has not completed")

type BuildEvidence struct {
	ProjectID, RepositoryID, InstallationID, WorkflowID, RunID           int64
	RunAttempt                                                           int
	FullName, Branch, CommitSHA, ImageRepository, ImageDigest, OIDCToken string
}
type WorkflowRun struct {
	ID, WorkflowID, RunAttempt              int64
	HeadSHA, HeadBranch, Status, Conclusion string
	RepositoryID                            int64
}
type Verifier struct {
	HTTP                                                                      *http.Client
	GitHubAPI, OIDCJWKS, OIDCIssuer, RegistryURL, RegistryUser, RegistryToken string
	InstallationToken                                                         func(context.Context, int64) (string, error)
}

func (v Verifier) client() *http.Client {
	if v.HTTP != nil {
		return v.HTTP
	}
	return &http.Client{Timeout: 8 * time.Second}
}
func (v Verifier) Verify(ctx context.Context, e BuildEvidence) error {
	if err := v.VerifySubmission(ctx, e); err != nil {
		return err
	}
	return v.VerifyCompletedRun(ctx, e)
}
func (v Verifier) VerifySubmission(ctx context.Context, e BuildEvidence) error {
	if e.ProjectID < 1 || e.RepositoryID < 1 || e.RunID < 1 || e.WorkflowID < 1 || e.RunAttempt < 1 || len(e.CommitSHA) != 40 || !strings.HasPrefix(e.ImageDigest, "sha256:") || len(e.ImageDigest) != 71 || e.OIDCToken == "" {
		return ErrUnverified
	}
	for _, value := range []string{e.CommitSHA, strings.TrimPrefix(e.ImageDigest, "sha256:")} {
		for _, ch := range value {
			if ch < '0' || ch > '9' && ch < 'a' || ch > 'f' {
				return ErrUnverified
			}
		}
	}
	if e.ImageRepository != "ghcr.io/"+strings.ToLower(e.FullName) {
		return ErrUnverified
	}
	if err := v.verifyOIDC(ctx, e); err != nil {
		return err
	}
	return v.verifyImage(ctx, e)
}
func (v Verifier) VerifyCompletedRun(ctx context.Context, e BuildEvidence) error {
	return v.verifyRun(ctx, e)
}
func (v Verifier) verifyOIDC(ctx context.Context, e BuildEvidence) error {
	parts := strings.Split(e.OIDCToken, ".")
	if len(parts) != 3 {
		return ErrUnverified
	}
	headerRaw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return ErrUnverified
	}
	var header struct{ Alg, Kid string }
	if json.Unmarshal(headerRaw, &header) != nil || header.Alg != "RS256" || header.Kid == "" {
		return ErrUnverified
	}
	jwksURL := v.OIDCJWKS
	if jwksURL == "" {
		jwksURL = "https://token.actions.githubusercontent.com/.well-known/jwks"
	}
	req, err := http.NewRequestWithContext(ctx, "GET", jwksURL, nil)
	if err != nil {
		return err
	}
	resp, err := v.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return ErrUnverified
	}
	var keys struct {
		Keys []struct{ Kid, Kty, Alg, N, E string } `json:"keys"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&keys) != nil {
		return ErrUnverified
	}
	var pub *rsa.PublicKey
	for _, key := range keys.Keys {
		if key.Kid == header.Kid && key.Kty == "RSA" && (key.Alg == "" || key.Alg == "RS256") {
			n, err1 := base64.RawURLEncoding.DecodeString(key.N)
			exp, err2 := base64.RawURLEncoding.DecodeString(key.E)
			if err1 != nil || err2 != nil || len(exp) > 4 || len(exp) == 0 {
				return ErrUnverified
			}
			exponent := 0
			for _, b := range exp {
				exponent = exponent*256 + int(b)
			}
			if exponent < 3 {
				return ErrUnverified
			}
			pub = &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: exponent}
			break
		}
	}
	if pub == nil {
		return ErrUnverified
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return ErrUnverified
	}
	hash := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if rsa.VerifyPKCS1v15(pub, crypto.SHA256, hash[:], sig) != nil {
		return ErrUnverified
	}
	body, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ErrUnverified
	}
	var claims struct {
		Issuer       string `json:"iss"`
		Audience     string `json:"aud"`
		Repository   string `json:"repository"`
		RepositoryID string `json:"repository_id"`
		Ref          string `json:"ref"`
		SHA          string `json:"sha"`
		RunID        string `json:"run_id"`
		RunAttempt   string `json:"run_attempt"`
		WorkflowRef  string `json:"workflow_ref"`
		Expires      int64  `json:"exp"`
		NotBefore    int64  `json:"nbf"`
		Issued       int64  `json:"iat"`
	}
	if json.Unmarshal(body, &claims) != nil {
		return ErrUnverified
	}
	issuer := v.OIDCIssuer
	if issuer == "" {
		issuer = "https://token.actions.githubusercontent.com"
	}
	now := time.Now().Unix()
	if claims.Issuer != issuer || claims.Audience != fmt.Sprintf("deployflow:project:%d", e.ProjectID) || claims.Repository != e.FullName || claims.RepositoryID != strconv.FormatInt(e.RepositoryID, 10) || claims.Ref != "refs/heads/"+e.Branch || claims.SHA != e.CommitSHA || claims.RunID != strconv.FormatInt(e.RunID, 10) || claims.RunAttempt != strconv.Itoa(e.RunAttempt) || claims.WorkflowRef != e.FullName+"/.github/workflows/deployflow-release.yml@refs/heads/"+e.Branch || claims.Expires <= now || claims.Expires > now+600 || claims.NotBefore > now+60 || claims.Issued > now+60 || claims.Issued < now-600 {
		return ErrUnverified
	}
	return nil
}
func (v Verifier) verifyRun(ctx context.Context, e BuildEvidence) error {
	base := v.GitHubAPI
	if base == "" {
		base = "https://api.github.com"
	}
	req, err := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(base, "/")+fmt.Sprintf("/repos/%s/actions/runs/%d", e.FullName, e.RunID), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if e.InstallationID > 0 {
		if v.InstallationToken == nil {
			return ErrUnverified
		}
		token, err := v.InstallationToken(ctx, e.InstallationID)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := v.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return ErrUnverified
	}
	var run struct {
		ID         int64  `json:"id"`
		WorkflowID int64  `json:"workflow_id"`
		RunAttempt int    `json:"run_attempt"`
		HeadSHA    string `json:"head_sha"`
		HeadBranch string `json:"head_branch"`
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
		Event      string `json:"event"`
		Path       string `json:"path"`
		Repository struct {
			ID int64 `json:"id"`
		} `json:"repository"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&run) != nil {
		return ErrUnverified
	}
	if run.ID != e.RunID || run.WorkflowID != e.WorkflowID || run.RunAttempt != e.RunAttempt || run.HeadSHA != e.CommitSHA || run.HeadBranch != e.Branch || run.Repository.ID != e.RepositoryID || run.Event != "push" || !strings.HasPrefix(run.Path, ".github/workflows/deployflow-release.yml@") {
		return ErrUnverified
	}
	if run.Status != "completed" {
		return ErrPending
	}
	if run.Conclusion != "success" {
		return ErrUnverified
	}
	return nil
}
func (v Verifier) verifyImage(ctx context.Context, e BuildEvidence) error {
	base := v.RegistryURL
	if base == "" {
		base = "https://ghcr.io"
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme != "https" && parsed.Hostname() != "127.0.0.1" && parsed.Hostname() != "localhost" {
		return ErrUnverified
	}
	path := strings.TrimPrefix(e.ImageRepository, "ghcr.io/")
	req, err := http.NewRequestWithContext(ctx, "HEAD", strings.TrimRight(base, "/")+"/v2/"+path+"/manifests/"+e.ImageDigest, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.oci.image.manifest.v1+json, application/vnd.oci.image.index.v1+json")
	resp, err := v.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	registryBearer := ""
	if resp.StatusCode == http.StatusUnauthorized {
		challenge := resp.Header.Get("WWW-Authenticate")
		if !strings.HasPrefix(challenge, "Bearer ") {
			return ErrUnverified
		}
		fields := map[string]string{}
		for _, field := range strings.Split(strings.TrimPrefix(challenge, "Bearer "), ",") {
			parts := strings.SplitN(strings.TrimSpace(field), "=", 2)
			if len(parts) == 2 {
				fields[parts[0]] = strings.Trim(parts[1], `"`)
			}
		}
		realm, parseErr := url.Parse(fields["realm"])
		registryHost := parsed.Hostname()
		if parseErr != nil || realm.Scheme != "https" && registryHost != "127.0.0.1" && registryHost != "localhost" || realm.Hostname() != registryHost || fields["scope"] != "repository:"+path+":pull" || fields["service"] != registryHost {
			return ErrUnverified
		}
		query := realm.Query()
		query.Set("service", fields["service"])
		query.Set("scope", fields["scope"])
		realm.RawQuery = query.Encode()
		tokenReq, err := http.NewRequestWithContext(ctx, "GET", realm.String(), nil)
		if err != nil {
			return err
		}
		if v.RegistryToken != "" {
			tokenReq.SetBasicAuth(v.RegistryUser, v.RegistryToken)
		}
		tokenResp, err := v.client().Do(tokenReq)
		if err != nil {
			return err
		}
		defer tokenResp.Body.Close()
		if tokenResp.StatusCode != 200 {
			return ErrUnverified
		}
		var tokenBody struct {
			Token       string `json:"token"`
			AccessToken string `json:"access_token"`
		}
		if json.NewDecoder(io.LimitReader(tokenResp.Body, 1<<20)).Decode(&tokenBody) != nil {
			return ErrUnverified
		}
		registryBearer = tokenBody.Token
		if registryBearer == "" {
			registryBearer = tokenBody.AccessToken
		}
		if registryBearer == "" {
			return ErrUnverified
		}
		retry, err := http.NewRequestWithContext(ctx, "HEAD", req.URL.String(), nil)
		if err != nil {
			return err
		}
		retry.Header.Set("Accept", req.Header.Get("Accept"))
		retry.Header.Set("Authorization", "Bearer "+registryBearer)
		resp, err = v.client().Do(retry)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
	}
	if resp.StatusCode != 200 || !strings.EqualFold(resp.Header.Get("Docker-Content-Digest"), e.ImageDigest) {
		return ErrUnverified
	}
	manifestReq, err := http.NewRequestWithContext(ctx, "GET", req.URL.String(), nil)
	if err != nil {
		return err
	}
	manifestReq.Header.Set("Accept", req.Header.Get("Accept"))
	if registryBearer != "" {
		manifestReq.Header.Set("Authorization", "Bearer "+registryBearer)
	}
	manifestResp, err := v.client().Do(manifestReq)
	if err != nil {
		return err
	}
	defer manifestResp.Body.Close()
	if manifestResp.StatusCode != 200 || !strings.EqualFold(manifestResp.Header.Get("Docker-Content-Digest"), e.ImageDigest) {
		return ErrUnverified
	}
	var manifest struct {
		MediaType   string            `json:"mediaType"`
		Annotations map[string]string `json:"annotations"`
	}
	if json.NewDecoder(io.LimitReader(manifestResp.Body, 1<<20)).Decode(&manifest) != nil || (manifest.MediaType != "application/vnd.oci.image.manifest.v1+json" && manifest.MediaType != "application/vnd.oci.image.index.v1+json") || manifest.Annotations["org.opencontainers.image.revision"] != e.CommitSHA {
		return ErrUnverified
	}
	return nil
}
