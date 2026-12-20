package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeDocker struct {
	ports       map[string]string
	pulled      []string
	recoveryURL string
	recovered   bool
}

func (f *fakeDocker) Pull(_ context.Context, image string) error {
	f.pulled = append(f.pulled, image)
	return nil
}
func (f *fakeDocker) Ensure(_ context.Context, name, image string, port int) (string, error) {
	if dest := f.ports[name]; dest != "" {
		return dest, nil
	}
	if f.recoveryURL != "" {
		f.ports[name] = f.recoveryURL
		f.recovered = true
		return f.recoveryURL, nil
	}
	return "", errors.New("missing fixture container")
}
func (f *fakeDocker) Port(_ context.Context, name string, port int) (string, error) {
	if dest := f.ports[name]; dest != "" {
		return dest, nil
	}
	return "", errors.New("missing fixture container")
}
func (f *fakeDocker) Remove(context.Context, string) error { return nil }
func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}
func TestDeploymentTrafficHealthAndRollback(t *testing.T) {
	old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "old") }))
	defer old.Close()
	candidate := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			w.WriteHeader(503)
			return
		}
		fmt.Fprint(w, "bad")
	}))
	defer candidate.Close()
	healthyApp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "new") }))
	defer healthyApp.Close()
	d := &fakeDocker{ports: map[string]string{containerName(7, 1): old.URL, containerName(7, 2): candidate.URL, containerName(7, 3): healthyApp.URL}}
	port := freePort(t)
	var mu sync.Mutex
	reports := []string{}
	rejectActivation := false
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/agent/targets" {
			_ = json.NewEncoder(w).Encode(map[string]any{"result": []activeTarget{{EnvironmentID: 7, TrafficPort: port, ContainerPort: 8080, LiveReleaseID: ptr(1), ImageRepository: "ghcr.io/owner/app", ImageDigest: "sha256:" + strings.Repeat("a", 64), HealthPath: "/health"}}})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/report") {
			var body struct {
				Status string `json:"status"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			reports = append(reports, body.Status)
			reject := rejectActivation && body.Status == "activating"
			mu.Unlock()
			if reject {
				w.WriteHeader(409)
				_ = json.NewEncoder(w).Encode(map[string]any{"message": "stale"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"result": map[string]any{}})
			return
		}
		http.NotFound(w, r)
	}))
	defer api.Close()
	v := state{APIURL: api.URL, Credential: strings.Repeat("a", 43)}
	routes := newTraffic()
	defer routes.Close(context.Background())
	if err := reconcileTraffic(context.Background(), v, d, routes); err != nil {
		t.Fatal(err)
	}
	fetch := func() string {
		t.Helper()
		resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/", port))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var b [32]byte
		n, _ := resp.Body.Read(b[:])
		return string(b[:n])
	}
	if got := fetch(); got != "old" {
		t.Fatalf("initial route %s", got)
	}
	job := deploymentJob{ID: 10, EnvironmentID: 7, ReleaseID: 2, Generation: 1, LeaseOwner: strings.Repeat("x", 32), ImageRepository: "ghcr.io/owner/app", ImageDigest: "sha256:" + strings.Repeat("a", 64), ContainerPort: 8080, TrafficPort: port, HealthPath: "/health"}
	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	if err := processJob(ctx, v, d, routes, job); err == nil {
		t.Fatal("unhealthy candidate accepted")
	}
	if got := fetch(); got != "old" {
		t.Fatalf("unhealthy candidate changed route: %s", got)
	}
	job.ID = 11
	job.ReleaseID = 3
	job.Generation = 2
	if err := processJob(context.Background(), v, d, routes, job); err != nil {
		t.Fatalf("healthy deployment: %v", err)
	}
	if got := fetch(); got != "new" {
		t.Fatalf("healthy candidate not serving: %s", got)
	}
	job.ID = 12
	job.ReleaseID = 1
	job.Generation = 3
	if err := processJob(context.Background(), v, d, routes, job); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if got := fetch(); got != "old" {
		t.Fatalf("rollback route: %s", got)
	}
	mu.Lock()
	rejectActivation = true
	mu.Unlock()
	job.ID = 13
	job.ReleaseID = 3
	job.Generation = 4
	if err := processJob(context.Background(), v, d, routes, job); err == nil {
		t.Fatal("stale activation accepted")
	}
	if got := fetch(); got != "old" {
		t.Fatalf("stale activation changed route: %s", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(reports) < 10 {
		t.Fatalf("missing status reports: %v", reports)
	}
}
func ptr(v int64) *int64 { return &v }

func TestRestartRestoresApprovedLiveRelease(t *testing.T) {
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	defer app.Close()
	port := freePort(t)
	digest := "sha256:" + strings.Repeat("a", 64)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"result": []activeTarget{{EnvironmentID: 9, TrafficPort: port, ContainerPort: 8080, LiveReleaseID: ptr(5), ImageRepository: "ghcr.io/owner/app", ImageDigest: digest, HealthPath: "/health"}}})
	}))
	defer api.Close()
	d := &fakeDocker{ports: map[string]string{}, recoveryURL: app.URL}
	routes := newTraffic()
	defer routes.Close(context.Background())
	if err := reconcileTraffic(context.Background(), state{APIURL: api.URL, Credential: strings.Repeat("a", 43)}, d, routes); err != nil {
		t.Fatal(err)
	}
	if !d.recovered || len(d.pulled) != 1 || d.pulled[0] != "ghcr.io/owner/app@"+digest || routes.Get(9) != app.URL {
		t.Fatalf("live release was not restored: %+v", d)
	}
}
