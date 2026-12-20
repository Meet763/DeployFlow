package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

type deploymentJob struct {
	ID              int64  `json:"id"`
	EnvironmentID   int64  `json:"environment_id"`
	ReleaseID       int64  `json:"release_id"`
	Generation      int64  `json:"generation"`
	LeaseOwner      string `json:"lease_owner"`
	ImageRepository string `json:"image_repository"`
	ImageDigest     string `json:"image_digest"`
	ContainerPort   int    `json:"container_port"`
	TrafficPort     int    `json:"traffic_port"`
	HealthPath      string `json:"health_path"`
}
type activeTarget struct {
	EnvironmentID   int64  `json:"environment_id"`
	TrafficPort     int    `json:"traffic_port"`
	ContainerPort   int    `json:"container_port"`
	LiveReleaseID   *int64 `json:"live_release_id"`
	ImageRepository string `json:"image_repository"`
	ImageDigest     string `json:"image_digest"`
	HealthPath      string `json:"health_path"`
}
type dockerRuntime interface {
	Pull(context.Context, string) error
	Ensure(context.Context, string, string, int) (string, error)
	Remove(context.Context, string) error
	Port(context.Context, string, int) (string, error)
}
type dockerCLI struct{}

func loginRegistry(ctx context.Context) error {
	user := os.Getenv("DEPLOYFLOW_REGISTRY_USER")
	token := os.Getenv("DEPLOYFLOW_REGISTRY_TOKEN")
	if user == "" && token == "" {
		return nil
	}
	if user == "" || token == "" {
		return errors.New("both registry username and token are required")
	}
	cmd := exec.CommandContext(ctx, "docker", "login", "ghcr.io", "--username", user, "--password-stdin")
	cmd.Stdin = strings.NewReader(token)
	raw, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("registry login failed: %w: %s", err, strings.TrimSpace(string(raw)))
	}
	return nil
}

func docker(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	raw, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("docker %s: %w: %s", args[0], err, strings.TrimSpace(string(raw)))
	}
	return strings.TrimSpace(string(raw)), nil
}
func (d dockerCLI) Pull(ctx context.Context, image string) error {
	_, err := docker(ctx, "pull", image)
	return err
}
func (d dockerCLI) Ensure(ctx context.Context, name, image string, port int) (string, error) {
	if existing, err := docker(ctx, "inspect", "--format", "{{.Config.Image}}|{{.State.Running}}", name); err == nil {
		parts := strings.Split(existing, "|")
		if len(parts) != 2 || parts[0] != image {
			return "", errors.New("existing container image does not match approved digest")
		}
		if parts[1] != "true" {
			if _, err := docker(ctx, "start", name); err != nil {
				return "", err
			}
		}
		return d.Port(ctx, name, port)
	}
	_, err := docker(ctx, "run", "-d", "--name", name, "--restart", "unless-stopped", "--read-only", "--tmpfs", "/tmp:rw,noexec,nosuid,size=64m", "--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--pids-limit", "256", "--memory", "512m", "--cpus", "1", "-p", fmt.Sprintf("127.0.0.1::%d", port), image)
	if err != nil {
		return "", err
	}
	return d.Port(ctx, name, port)
}
func (d dockerCLI) Port(ctx context.Context, name string, port int) (string, error) {
	out, err := docker(ctx, "port", name, fmt.Sprintf("%d/tcp", port))
	if err != nil {
		return "", err
	}
	parts := strings.Split(strings.TrimSpace(out), "\n")
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(part, "127.0.0.1:") {
			p := strings.TrimPrefix(part, "127.0.0.1:")
			if _, err := strconv.Atoi(p); err == nil {
				return "http://127.0.0.1:" + p, nil
			}
		}
	}
	return "", errors.New("container has no loopback port mapping")
}
func (d dockerCLI) Remove(ctx context.Context, name string) error {
	_, err := docker(ctx, "rm", "-f", name)
	return err
}
func containerName(environmentID, releaseID int64) string {
	return fmt.Sprintf("deployflow-%d-%d", environmentID, releaseID)
}

type route struct {
	mu     sync.RWMutex
	target string
}
type traffic struct {
	mu      sync.Mutex
	routes  map[int64]*route
	ports   map[int64]int
	servers map[int64]*http.Server
}

func newTraffic() *traffic {
	return &traffic{routes: map[int64]*route{}, ports: map[int64]int{}, servers: map[int64]*http.Server{}}
}
func (t *traffic) Set(environmentID int64, port int, target string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if existing, ok := t.ports[environmentID]; ok && existing != port {
		return errors.New("traffic port changed while agent is running")
	}
	r, ok := t.routes[environmentID]
	if !ok {
		listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err != nil {
			return err
		}
		r = &route{}
		t.routes[environmentID] = r
		t.ports[environmentID] = port
		handler := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			r.mu.RLock()
			dest := r.target
			r.mu.RUnlock()
			if dest == "" {
				http.Error(w, "No active release", http.StatusServiceUnavailable)
				return
			}
			u, err := url.Parse(dest)
			if err != nil {
				http.Error(w, "Invalid route", 502)
				return
			}
			proxy := httputil.NewSingleHostReverseProxy(u)
			proxy.ServeHTTP(w, req)
		})
		server := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}
		t.servers[environmentID] = server
		go server.Serve(listener)
	}
	r.mu.Lock()
	r.target = target
	r.mu.Unlock()
	return nil
}
func (t *traffic) Get(environmentID int64) string {
	t.mu.Lock()
	r := t.routes[environmentID]
	t.mu.Unlock()
	if r == nil {
		return ""
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.target
}
func (t *traffic) Close(ctx context.Context) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, s := range t.servers {
		_ = s.Shutdown(ctx)
	}
}
func reconcileTraffic(ctx context.Context, v state, d dockerRuntime, t *traffic) error {
	var targets []activeTarget
	if err := request(ctx, "GET", v.APIURL+"/api/v1/agent/targets", v.Credential, nil, &targets); err != nil {
		return err
	}
	for _, target := range targets {
		destination := ""
		if target.LiveReleaseID != nil {
			if !validImage(target.ImageRepository, target.ImageDigest) || target.HealthPath == "" {
				return errors.New("invalid live release target")
			}
			image := target.ImageRepository + "@" + target.ImageDigest
			if err := d.Pull(ctx, image); err != nil {
				return err
			}
			p, err := d.Ensure(ctx, containerName(target.EnvironmentID, *target.LiveReleaseID), image, target.ContainerPort)
			if err != nil {
				return err
			}
			if err := healthy(ctx, p, target.HealthPath); err != nil {
				return err
			}
			destination = p
		}
		if err := t.Set(target.EnvironmentID, target.TrafficPort, destination); err != nil {
			return err
		}
	}
	return nil
}
func validImage(repository, digest string) bool {
	if !strings.HasPrefix(repository, "ghcr.io/") || len(repository) <= len("ghcr.io/") || !strings.HasPrefix(digest, "sha256:") || len(digest) != 71 {
		return false
	}
	for _, c := range strings.TrimPrefix(digest, "sha256:") {
		if c < '0' || c > '9' && c < 'a' || c > 'f' {
			return false
		}
	}
	return true
}
func report(ctx context.Context, v state, j deploymentJob, status, failure string) error {
	return request(ctx, "POST", v.APIURL+fmt.Sprintf("/api/v1/agent/jobs/%d/report", j.ID), v.Credential, map[string]any{"generation": j.Generation, "lease_owner": j.LeaseOwner, "status": status, "failure": failure}, nil)
}
func healthy(ctx context.Context, destination, path string) error {
	client := &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	limit, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	for {
		req, _ := http.NewRequestWithContext(limit, "GET", destination+path, nil)
		resp, err := client.Do(req)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				return nil
			}
		}
		select {
		case <-limit.Done():
			return errors.New("candidate health check failed")
		case <-ticker.C:
		}
	}
}
func processJob(ctx context.Context, v state, d dockerRuntime, t *traffic, j deploymentJob) error {
	if j.ID < 1 || j.EnvironmentID < 1 || j.ReleaseID < 1 || j.Generation < 1 || len(j.LeaseOwner) != 32 || !validImage(j.ImageRepository, j.ImageDigest) || j.ContainerPort < 1 || j.TrafficPort < 1024 || !strings.HasPrefix(j.HealthPath, "/") {
		return errors.New("invalid deployment command")
	}
	work, cancel := context.WithCancel(ctx)
	defer cancel()
	renewError := make(chan error, 1)
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-work.Done():
				return
			case <-ticker.C:
				if err := report(work, v, j, "renew", ""); err != nil {
					select {
					case renewError <- err:
					default:
					}
					cancel()
					return
				}
			}
		}
	}()
	fail := func(err error, message string) error {
		_ = report(context.Background(), v, j, "failed", message)
		return err
	}
	image := j.ImageRepository + "@" + j.ImageDigest
	if err := d.Pull(work, image); err != nil {
		return fail(err, "Image pull failed.")
	}
	name := containerName(j.EnvironmentID, j.ReleaseID)
	destination, err := d.Ensure(work, name, image, j.ContainerPort)
	if err != nil {
		return fail(err, "Candidate startup failed.")
	}
	if err := report(work, v, j, "checking", ""); err != nil {
		return err
	}
	if err := healthy(work, destination, j.HealthPath); err != nil {
		return fail(err, "Candidate health check failed.")
	}
	if err := report(work, v, j, "activating", ""); err != nil {
		return err
	}
	old := t.Get(j.EnvironmentID)
	if err := t.Set(j.EnvironmentID, j.TrafficPort, destination); err != nil {
		return fail(err, "Traffic switch failed.")
	}
	if err := report(work, v, j, "succeeded", ""); err != nil {
		_ = t.Set(j.EnvironmentID, j.TrafficPort, old)
		return err
	}
	select {
	case err := <-renewError:
		return err
	default:
	}
	return nil
}
