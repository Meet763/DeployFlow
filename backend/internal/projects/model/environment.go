package model

type CreateEnvironmentRequest struct {
	Name string `json:"name"`
}

type EnvironmentResponse struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}
