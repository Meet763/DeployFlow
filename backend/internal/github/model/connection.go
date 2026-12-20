package model

type SelectRepositoryRequest struct {
	InstallationID int64  `json:"installation_id"`
	FullName       string `json:"full_name"`
	Branch         string `json:"branch"`
}
