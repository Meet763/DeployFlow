package repository

import (
	"encoding/json"
	"time"
)

type Resource struct {
	ID            int64      `json:"id"`
	WorkspaceID   int64      `json:"workspace_id"`
	ServerID      int64      `json:"server_id"`
	EnvironmentID *int64     `json:"environment_id,omitempty"`
	Name          string     `json:"name"`
	Alias         string     `json:"alias"`
	IntervalHours int        `json:"interval_hours,omitempty"`
	RetentionDays int        `json:"retention_days,omitempty"`
	Enabled       bool       `json:"enabled,omitempty"`
	NextRunAt     *time.Time `json:"next_run_at,omitempty"`
}
type Job struct {
	ID               int64           `json:"id"`
	WorkspaceID      int64           `json:"workspace_id"`
	ServerID         int64           `json:"server_id"`
	FileRootID       *int64          `json:"file_root_id,omitempty"`
	DatabaseTargetID *int64          `json:"database_target_id,omitempty"`
	Kind             string          `json:"kind"`
	Status           string          `json:"status"`
	Args             json.RawMessage `json:"args"`
	Result           json.RawMessage `json:"result,omitempty"`
	ErrorCode        string          `json:"error_code,omitempty"`
	LeaseOwner       string          `json:"lease_owner,omitempty"`
	Attempts         int             `json:"attempts"`
	CreatedAt        time.Time       `json:"created_at"`
	CompletedAt      *time.Time      `json:"completed_at,omitempty"`
	Alias            string          `json:"alias,omitempty"`
}
type NewJob struct {
	WorkspaceID, UserID, ResourceID int64
	Kind, IdempotencyKey            string
	Args                            json.RawMessage
}
type Report struct {
	ServerID, JobID               int64
	LeaseOwner, Status, ErrorCode string
	Result                        json.RawMessage
}
type Setting struct {
	WorkspaceID         int64 `json:"workspace_id"`
	Version             int64 `json:"version"`
	TrashRetentionDays  int   `json:"trash_retention_days"`
	BackupRetentionDays int   `json:"backup_retention_days"`
}
type CredentialReference struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Purpose  string `json:"purpose"`
	AgentKey string `json:"agent_key"`
	Status   string `json:"status"`
}
type Audit struct {
	ID         int64     `json:"id"`
	ActorType  string    `json:"actor_type"`
	Action     string    `json:"action"`
	TargetType string    `json:"target_type"`
	TargetID   *int64    `json:"target_id"`
	Outcome    string    `json:"outcome"`
	CreatedAt  time.Time `json:"created_at"`
}
