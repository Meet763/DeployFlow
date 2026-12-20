package model

type CreateRequest struct {
	Name string `json:"name"`
}
type Workspace struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}
