package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

type state struct {
	APIURL            string `json:"api_url"`
	ServerID          int64  `json:"server_id"`
	WorkspaceID       int64  `json:"workspace_id"`
	Credential        string `json:"credential"`
	CredentialVersion int64  `json:"credential_version"`
}
type envelope struct {
	Message string          `json:"message"`
	Result  json.RawMessage `json:"result"`
}

var client = &http.Client{Timeout: 10 * time.Second}

func request(ctx context.Context, method, url, credential string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, reader)
	if err != nil {
		return err
	}
	if credential != "" {
		req.Header.Set("Authorization", "Bearer "+credential)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var value envelope
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&value); err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("API returned %d: %s", resp.StatusCode, value.Message)
	}
	if out != nil {
		return json.Unmarshal(value.Result, out)
	}
	return nil
}
func save(path string, v state) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".agent-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := file.Chmod(0600); err != nil {
		file.Close()
		return err
	}
	if _, err := file.Write(raw); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
func load(path string) (state, error) {
	info, err := os.Stat(path)
	if err != nil {
		return state{}, err
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return state{}, errors.New("agent state must be readable only by its owner")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return state{}, err
	}
	var v state
	if err := json.Unmarshal(raw, &v); err != nil {
		return state{}, err
	}
	if v.Credential == "" || v.APIURL == "" || v.ServerID < 1 {
		return state{}, errors.New("invalid agent state")
	}
	return v, nil
}
func normalize(raw string) (string, error) {
	raw = strings.TrimRight(raw, "/")
	if !strings.HasPrefix(raw, "https://") && !(strings.HasPrefix(raw, "http://127.0.0.1:") || strings.HasPrefix(raw, "http://localhost:")) {
		return "", errors.New("API URL must use HTTPS outside localhost")
	}
	return raw, nil
}
func capabilities() map[string]any {
	_, err := exec.LookPath("docker")
	return map[string]any{"os": runtime.GOOS, "arch": runtime.GOARCH, "docker_available": err == nil, "agent_version": "0.1.0"}
}
func enroll(ctx context.Context, api, code, path string) error {
	api, err := normalize(api)
	if err != nil {
		return err
	}
	if len(code) != 43 {
		return errors.New("invalid enrollment code")
	}
	var result state
	err = request(ctx, "POST", api+"/api/v1/agent/enroll", "", map[string]string{"code": code}, &result)
	if err != nil {
		return err
	}
	result.APIURL = api
	return save(path, result)
}
func run(ctx context.Context, path string, once bool) error {
	v, err := load(path)
	if err != nil {
		return err
	}
	runtime := dockerCLI{}
	if err := loginRegistry(ctx); err != nil {
		return err
	}
	routes := newTraffic()
	defer routes.Close(context.Background())
	if err := reconcileTraffic(ctx, v, runtime, routes); err != nil {
		return err
	}
	for {
		if err := request(ctx, "POST", v.APIURL+"/api/v1/agent/heartbeat", v.Credential, map[string]any{"capabilities": capabilities()}, nil); err != nil {
			return err
		}
		var commands struct {
			Commands []deploymentJob `json:"commands"`
		}
		if err := request(ctx, "GET", v.APIURL+"/api/v1/agent/commands", v.Credential, nil, &commands); err != nil {
			return err
		}
		for _, command := range commands.Commands {
			if err := processJob(ctx, v, runtime, routes, command); err != nil {
				return err
			}
		}
		var operations struct {
			Commands []operationCommand `json:"commands"`
		}
		if err := request(ctx, "GET", v.APIURL+"/api/v1/agent/operations/commands", v.Credential, nil, &operations); err != nil {
			return err
		}
		for _, command := range operations.Commands {
			if err := runOperation(ctx, v, command); err != nil {
				return err
			}
		}
		if once {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(20 * time.Second):
		}
	}
}
func rotate(ctx context.Context, path string) error {
	v, err := load(path)
	if err != nil {
		return err
	}
	var result struct {
		Credential string `json:"credential"`
		Version    int64  `json:"credential_version"`
	}
	if err := request(ctx, "POST", v.APIURL+"/api/v1/agent/rotate", v.Credential, map[string]any{}, &result); err != nil {
		return err
	}
	if len(result.Credential) != 43 {
		return errors.New("invalid rotated credential")
	}
	v.Credential = result.Credential
	v.CredentialVersion = result.Version
	return save(path, v)
}
func main() {
	mode := flag.String("mode", "run", "enroll, run or rotate")
	api := flag.String("api", "", "API base URL for enrollment")
	codeStdin := flag.Bool("code-stdin", false, "read enrollment code from stdin")
	statePath := flag.String("state", "/var/lib/deployflow-agent/agent.json", "agent state path")
	once := flag.Bool("once", false, "run one heartbeat and poll cycle")
	flag.Parse()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	var err error
	switch *mode {
	case "enroll":
		if !*codeStdin {
			err = errors.New("use -code-stdin to enroll")
			break
		}
		raw, readErr := io.ReadAll(io.LimitReader(os.Stdin, 128))
		if readErr != nil {
			err = readErr
			break
		}
		err = enroll(ctx, *api, strings.TrimSpace(string(raw)), *statePath)
	case "run":
		err = run(ctx, *statePath, *once)
	case "rotate":
		err = rotate(ctx, *statePath)
	default:
		err = errors.New("unknown mode")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
