package repository

type Installation struct {
	ID      int64  `json:"id"`
	Account string `json:"account"`
	Status  string `json:"status"`
}
type Connection struct {
	ProjectID      int64  `json:"project_id"`
	InstallationID *int64 `json:"installation_id"`
	RepositoryID   int64  `json:"repository_id"`
	FullName       string `json:"full_name"`
	Branch         string `json:"branch"`
	Private        bool   `json:"private"`
	Status         string `json:"status"`
}
type BindParams struct {
	UserID, WorkspaceID, ProjectID, InstallationID, RepositoryID int64
	FullName, Branch                                             string
	Private                                                      bool
}
type BindInstallationParams struct {
	UserID, WorkspaceID, InstallationID, AccountID int64
	AccountLogin                                   string
	RepositoryIDs                                  []int64
}
type WebhookEvent struct {
	DeliveryID, EventName, Action string
	InstallationID                *int64
	RepositoryIDs                 []int64
	Payload                       []byte
}
