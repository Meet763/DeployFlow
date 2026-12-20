package repository

type Project struct {
	ID          int64
	WorkspaceID int64
	Name        string
}
type CreateParams struct {
	UserID      int64
	WorkspaceID int64
	Name        string
}

type Environment struct {
	ID   int64
	Name string
}
