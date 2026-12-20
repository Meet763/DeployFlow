package model

type CreateProjectRequest struct {
	Name string `json:"name"`
}
type ProjectResponse struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}
