package github

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

var ErrDenied = errors.New("github access denied")
var ErrMissing = errors.New("github resource unavailable")

type Repo struct {
	ID            int64  `json:"id"`
	FullName      string `json:"full_name"`
	Private       bool   `json:"private"`
	DefaultBranch string `json:"default_branch"`
	Archived      bool   `json:"archived"`
}
type Installation struct {
	ID      int64 `json:"id"`
	AppID   int64 `json:"app_id"`
	Account struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
	} `json:"account"`
	Permissions map[string]string `json:"permissions"`
	SuspendedAt *time.Time        `json:"suspended_at"`
}
type Branch struct {
	Name string `json:"name"`
}
type Provider interface {
	PublicRepo(context.Context, string) (Repo, error)
	Installation(context.Context, int64) (Installation, error)
	InstallationRepos(context.Context, int64) ([]Repo, error)
	Branches(context.Context, int64, string) ([]Branch, error)
	UserAccessibleRepos(context.Context, string, int64) ([]Repo, error)
}
type cachedToken struct {
	value   string
	expires time.Time
}
type Client struct {
	BaseURL      string
	OAuthURL     string
	HTTP         *http.Client
	AppID        int64
	ClientID     string
	ClientSecret string
	PrivateKey   *rsa.PrivateKey
	mu           sync.Mutex
	tokens       map[int64]cachedToken
}

func NewClientFromEnv() (*Client, error) {
	base := os.Getenv("GITHUB_API_BASE_URL")
	if base == "" {
		base = "https://api.github.com"
	}
	appID := int64(0)
	if raw := os.Getenv("GITHUB_APP_ID"); raw != "" {
		var err error
		appID, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || appID < 1 {
			return nil, errors.New("invalid GITHUB_APP_ID")
		}
	}
	var key *rsa.PrivateKey
	if path := os.Getenv("GITHUB_PRIVATE_KEY_PATH"); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, errors.New("unable to read GitHub App private key")
		}
		block, _ := pem.Decode(data)
		if block == nil {
			return nil, errors.New("invalid GitHub App private key")
		}
		parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err == nil {
			key, _ = parsed.(*rsa.PrivateKey)
		} else {
			key, err = x509.ParsePKCS1PrivateKey(block.Bytes)
		}
		if err != nil || key == nil {
			return nil, errors.New("invalid GitHub App private key")
		}
	}
	oauth := os.Getenv("GITHUB_OAUTH_BASE_URL")
	if oauth == "" {
		oauth = "https://github.com"
	}
	return &Client{BaseURL: strings.TrimRight(base, "/"), OAuthURL: strings.TrimRight(oauth, "/"), HTTP: &http.Client{Timeout: 8 * time.Second}, AppID: appID, ClientID: os.Getenv("GITHUB_CLIENT_ID"), ClientSecret: os.Getenv("GITHUB_CLIENT_SECRET"), PrivateKey: key, tokens: map[int64]cachedToken{}}, nil
}
func (c *Client) Configured() bool { return c.AppID > 0 && c.PrivateKey != nil }
func (c *Client) do(ctx context.Context, method, path, token string, body io.Reader, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return ErrDenied
	}
	if resp.StatusCode == 404 {
		return ErrMissing
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("github status %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(out)
}
func (c *Client) PublicRepo(ctx context.Context, full string) (Repo, error) {
	var r Repo
	err := c.do(ctx, "GET", "/repos/"+full, "", nil, &r)
	if err == nil && r.Private {
		return Repo{}, ErrDenied
	}
	return r, err
}
func (c *Client) appJWT() (string, error) {
	if !c.Configured() {
		return "", ErrDenied
	}
	now := time.Now()
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	payload, _ := json.Marshal(map[string]any{"iat": now.Add(-time.Minute).Unix(), "exp": now.Add(8 * time.Minute).Unix(), "iss": c.AppID})
	unsigned := header + "." + base64.RawURLEncoding.EncodeToString(payload)
	hash := sha256.Sum256([]byte(unsigned))
	sig, err := rsa.SignPKCS1v15(rand.Reader, c.PrivateKey, crypto.SHA256, hash[:])
	if err != nil {
		return "", err
	}
	return unsigned + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}
func (c *Client) Installation(ctx context.Context, id int64) (Installation, error) {
	jwt, err := c.appJWT()
	if err != nil {
		return Installation{}, err
	}
	var value Installation
	err = c.do(ctx, "GET", fmt.Sprintf("/app/installations/%d", id), jwt, nil, &value)
	return value, err
}
func (c *Client) token(ctx context.Context, id int64) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if t := c.tokens[id]; t.value != "" && time.Until(t.expires) > 2*time.Minute {
		return t.value, nil
	}
	jwt, err := c.appJWT()
	if err != nil {
		return "", err
	}
	var response struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	err = c.do(ctx, "POST", fmt.Sprintf("/app/installations/%d/access_tokens", id), jwt, strings.NewReader("{}"), &response)
	if err != nil {
		return "", err
	}
	if response.Token == "" || !response.ExpiresAt.After(time.Now()) {
		return "", ErrDenied
	}
	c.tokens[id] = cachedToken{response.Token, response.ExpiresAt}
	return response.Token, nil
}
func (c *Client) InstallationToken(ctx context.Context, id int64) (string, error) {
	return c.token(ctx, id)
}
func (c *Client) InstallationRepos(ctx context.Context, id int64) ([]Repo, error) {
	token, err := c.token(ctx, id)
	if err != nil {
		return nil, err
	}
	repos := []Repo{}
	for page := 1; page <= 100; page++ {
		var response struct {
			Repositories []Repo `json:"repositories"`
			TotalCount   int    `json:"total_count"`
		}
		err = c.do(ctx, "GET", fmt.Sprintf("/installation/repositories?per_page=100&page=%d", page), token, nil, &response)
		if err != nil {
			return nil, err
		}
		repos = append(repos, response.Repositories...)
		if len(response.Repositories) < 100 || len(repos) >= response.TotalCount {
			return repos, nil
		}
	}
	return nil, errors.New("github repository pagination limit exceeded")
}
func (c *Client) Branches(ctx context.Context, installationID int64, full string) ([]Branch, error) {
	token := ""
	var err error
	if installationID > 0 {
		token, err = c.token(ctx, installationID)
		if err != nil {
			return nil, err
		}
	}
	branches := []Branch{}
	for page := 1; page <= 100; page++ {
		var batch []Branch
		err = c.do(ctx, "GET", "/repos/"+full+"/branches?per_page=100&page="+strconv.Itoa(page), token, nil, &batch)
		if err != nil {
			return nil, err
		}
		branches = append(branches, batch...)
		if len(batch) < 100 {
			return branches, nil
		}
	}
	return nil, errors.New("github branch pagination limit exceeded")
}
func (c *Client) UserAccessibleRepos(ctx context.Context, code string, id int64) ([]Repo, error) {
	if c.ClientID == "" || c.ClientSecret == "" || code == "" {
		return nil, ErrDenied
	}
	values := url.Values{"client_id": {c.ClientID}, "client_secret": {c.ClientSecret}, "code": {code}}
	req, err := http.NewRequestWithContext(ctx, "POST", c.OAuthURL+"/login/oauth/access_token", strings.NewReader(values.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, ErrDenied
	}
	var token struct {
		AccessToken string `json:"access_token"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&token) != nil || token.AccessToken == "" {
		return nil, ErrDenied
	}
	found := false
	for page := 1; page <= 100; page++ {
		var batch struct {
			Installations []Installation `json:"installations"`
			TotalCount    int            `json:"total_count"`
		}
		err = c.do(ctx, "GET", fmt.Sprintf("/user/installations?per_page=100&page=%d", page), token.AccessToken, nil, &batch)
		if err != nil {
			return nil, err
		}
		for _, item := range batch.Installations {
			if item.ID == id {
				found = true
			}
		}
		if found {
			break
		}
		if len(batch.Installations) < 100 || page*100 >= batch.TotalCount {
			return nil, ErrDenied
		}
	}
	if !found {
		return nil, errors.New("github installation pagination limit exceeded")
	}
	repos := []Repo{}
	for page := 1; page <= 100; page++ {
		var batch struct {
			Repositories []Repo `json:"repositories"`
			TotalCount   int    `json:"total_count"`
		}
		err := c.do(ctx, "GET", fmt.Sprintf("/user/installations/%d/repositories?per_page=100&page=%d", id, page), token.AccessToken, nil, &batch)
		if err != nil {
			return nil, err
		}
		repos = append(repos, batch.Repositories...)
		if len(batch.Repositories) < 100 || len(repos) >= batch.TotalCount {
			return repos, nil
		}
	}
	return nil, errors.New("github user repository pagination limit exceeded")
}
func validFullName(value string) bool {
	parts := strings.Split(value, "/")
	if len(parts) != 2 {
		return false
	}
	for _, part := range parts {
		if len(part) < 1 || len(part) > 100 || part == "." || part == ".." {
			return false
		}
		for _, ch := range part {
			if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '-' || ch == '_' || ch == '.') {
				return false
			}
		}
	}
	return true
}
func InstallURL(slug, state string) string {
	return "https://github.com/apps/" + url.PathEscape(slug) + "/installations/new?state=" + url.QueryEscape(state)
}
