package repository

type PendingUser struct {
	Email        string
	PasswordHash string
}

type UserCredentials struct {
	ID           int64
	Email        string
	PasswordHash string
	Status       string
}
