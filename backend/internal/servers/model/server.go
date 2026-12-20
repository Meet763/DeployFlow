package model

import "encoding/json"

type CreateRequest struct {
	Name string `json:"name"`
}
type HeartbeatRequest struct {
	Capabilities json.RawMessage `json:"capabilities"`
}
type ServerResponse struct {
	ID                int64  `json:"id"`
	Name              string `json:"name"`
	Status            string `json:"status"`
	Online            bool   `json:"online"`
	LastSeenAt        any    `json:"last_seen_at"`
	Capabilities      any    `json:"capabilities"`
	CredentialVersion int64  `json:"credential_version"`
}
type EnrollmentResponse struct {
	ServerID          int64  `json:"server_id"`
	WorkspaceID       int64  `json:"workspace_id"`
	Credential        string `json:"credential"`
	CredentialVersion int64  `json:"credential_version"`
}
