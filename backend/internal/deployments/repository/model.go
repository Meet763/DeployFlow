package repository

import "time"

type Source struct {
	ProjectID, RepositoryID, InstallationID int64
	FullName, Branch, Status                string
}
type Build struct {
	ID, ProjectID, RepositoryID, WorkflowID, RunID  int64
	RunAttempt                                      int
	CommitSHA, Branch, ImageRepository, ImageDigest string
}
type Submission struct {
	ID int64
	Build
	InstallationID int64
	Status         string
}
type SubmissionView struct {
	ID        int64  `json:"id"`
	Status    string `json:"status"`
	Failure   string `json:"failure,omitempty"`
	ReleaseID *int64 `json:"release_id,omitempty"`
}
type ReleaseView struct {
	ID              int64     `json:"id"`
	CommitSHA       string    `json:"commit_sha"`
	ImageRepository string    `json:"image_repository"`
	ImageDigest     string    `json:"image_digest"`
	RunID           int64     `json:"run_id"`
	CreatedAt       time.Time `json:"created_at"`
}
type JobView struct {
	ID         int64     `json:"id"`
	ReleaseID  int64     `json:"release_id"`
	Operation  string    `json:"operation"`
	Status     string    `json:"status"`
	Generation int64     `json:"generation"`
	Failure    string    `json:"failure"`
	CreatedAt  time.Time `json:"created_at"`
}
type EventView struct {
	Event     string    `json:"event"`
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"created_at"`
}
type Target struct {
	EnvironmentID     int64  `json:"environment_id"`
	ProjectID         int64  `json:"project_id"`
	ServerID          int64  `json:"server_id"`
	Generation        int64  `json:"generation"`
	ContainerPort     int    `json:"container_port"`
	TrafficPort       int    `json:"traffic_port"`
	HealthPath        string `json:"health_path"`
	LiveReleaseID     *int64 `json:"live_release_id"`
	PreviousReleaseID *int64 `json:"previous_release_id"`
}
type ActiveTarget struct {
	EnvironmentID   int64  `json:"environment_id"`
	TrafficPort     int    `json:"traffic_port"`
	ContainerPort   int    `json:"container_port"`
	LiveReleaseID   *int64 `json:"live_release_id"`
	ImageRepository string `json:"image_repository,omitempty"`
	ImageDigest     string `json:"image_digest,omitempty"`
	HealthPath      string `json:"health_path"`
}
type Job struct {
	ID                int64      `json:"id"`
	EnvironmentID     int64      `json:"environment_id"`
	ServerID          int64      `json:"server_id"`
	ReleaseID         int64      `json:"release_id"`
	Generation        int64      `json:"generation"`
	IdempotencyKey    string     `json:"idempotency_key,omitempty"`
	Operation         string     `json:"operation"`
	Status            string     `json:"status"`
	LeaseOwner        string     `json:"lease_owner,omitempty"`
	ImageRepository   string     `json:"image_repository,omitempty"`
	ImageDigest       string     `json:"image_digest,omitempty"`
	HealthPath        string     `json:"health_path,omitempty"`
	ContainerPort     int        `json:"container_port,omitempty"`
	TrafficPort       int        `json:"traffic_port,omitempty"`
	Attempts          int        `json:"attempts"`
	PreviousReleaseID *int64     `json:"previous_release_id,omitempty"`
	LeaseUntil        *time.Time `json:"lease_until,omitempty"`
}
type RequestJob struct {
	UserID, WorkspaceID, ProjectID, EnvironmentID, ReleaseID int64
	IdempotencyKey, Operation                                string
}
type Report struct {
	ServerID, JobID, Generation int64
	LeaseOwner, Status, Failure string
}
