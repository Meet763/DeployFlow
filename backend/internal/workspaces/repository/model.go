package repository

type Workspace struct {
	ID   int64
	Name string
	Role string
}

type Member struct {
	UserID int64
	Email  string
	Role   string
}
