package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestAgentEnrollmentHeartbeatPollAndRotation(t *testing.T) {
	credential := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	rotated := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	heartbeats := 0
	polls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/agent/enroll":
			json.NewEncoder(w).Encode(map[string]any{"message": "ok", "result": map[string]any{"server_id": 7, "workspace_id": 3, "credential": credential, "credential_version": 1}})
		case "/api/v1/agent/heartbeat":
			if r.Header.Get("Authorization") != "Bearer "+credential && r.Header.Get("Authorization") != "Bearer "+rotated {
				w.WriteHeader(401)
				json.NewEncoder(w).Encode(map[string]any{"message": "denied"})
				return
			}
			heartbeats++
			json.NewEncoder(w).Encode(map[string]any{"message": "ok", "result": map[string]any{}})
		case "/api/v1/agent/targets":
			json.NewEncoder(w).Encode(map[string]any{"message": "ok", "result": []any{}})
		case "/api/v1/agent/commands":
			polls++
			json.NewEncoder(w).Encode(map[string]any{"message": "ok", "result": map[string]any{"commands": []any{}}})
		case "/api/v1/agent/operations/commands":
			json.NewEncoder(w).Encode(map[string]any{"message": "ok", "result": map[string]any{"commands": []any{}}})
		case "/api/v1/agent/rotate":
			json.NewEncoder(w).Encode(map[string]any{"message": "ok", "result": map[string]any{"credential": rotated, "credential_version": 2}})
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "agent.json")
	code := "ccccccccccccccccccccccccccccccccccccccccccc"
	if err := enroll(context.Background(), server.URL, code, path); err != nil {
		t.Fatal(err)
	}
	if err := run(context.Background(), path, true); err != nil {
		t.Fatal(err)
	}
	if err := rotate(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	state, err := load(path)
	if err != nil || state.Credential != rotated || state.CredentialVersion != 2 {
		t.Fatalf("rotated state %+v %v", state, err)
	}
	if err := run(context.Background(), path, true); err != nil {
		t.Fatal(err)
	}
	if heartbeats != 2 || polls != 2 {
		t.Fatalf("protocol calls %d %d", heartbeats, polls)
	}
}
