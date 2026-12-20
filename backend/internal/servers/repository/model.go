package repository

import "time"

type Server struct {
	ID, WorkspaceID   int64
	Name, Status      string
	LastSeenAt        *time.Time
	Capabilities      []byte
	CredentialVersion int64
}
type EnrollResult struct{ ServerID, WorkspaceID, CredentialVersion int64 }
