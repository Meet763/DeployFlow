package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
	"deployflow/backend/internal/identity/model"
	"deployflow/backend/internal/identity/repository"
)

type PendingUsers interface {
	CreatePending(context.Context, repository.PendingUser) error
}

type Credentials interface {
	FindCredentials(context.Context, string) (repository.UserCredentials, error)
	CreateSession(context.Context, int64, []byte, time.Time) error
	SessionUser(context.Context, []byte) (repository.UserCredentials, error)
	DeleteSession(context.Context, []byte) error
}

type Service struct {
	Users              PendingUsers
	Credentials        Credentials
	WorkspaceAvailable func(context.Context, int64) (bool, error)
}

var ErrInvalidSignup = errors.New("Enter a valid email and a password of at least 15 characters and at most 72 bytes.")

func (s Service) Signup(ctx context.Context, request model.SignupRequest) (model.SignupResponse, error) {
	email := strings.ToLower(strings.TrimSpace(request.Email))
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || len(email) > 254 ||
		utf8.RuneCountInString(request.Password) < 15 || len(request.Password) > 72 {
		return model.SignupResponse{}, ErrInvalidSignup
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(request.Password), bcrypt.DefaultCost)
	if err != nil {
		return model.SignupResponse{}, err
	}
	err = s.Users.CreatePending(ctx, repository.PendingUser{Email: email, PasswordHash: string(hash)})
	return model.SignupResponse{Accepted: err == nil}, err
}

var ErrInvalidLogin = errors.New("Email or password is incorrect.")

func (s Service) Login(ctx context.Context, request model.LoginRequest) (model.LoginResponse, string, error) {
	email := strings.ToLower(strings.TrimSpace(request.Email))
	user, err := s.Credentials.FindCredentials(ctx, email)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return model.LoginResponse{}, "", err
	}
	if err != nil || user.Status != "active" ||
		bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(request.Password)) != nil {
		return model.LoginResponse{}, "", ErrInvalidLogin
	}
	var token [32]byte
	if _, err := rand.Read(token[:]); err != nil {
		return model.LoginResponse{}, "", err
	}
	hash := sha256.Sum256(token[:])
	if err := s.Credentials.CreateSession(ctx, user.ID, hash[:], time.Now().Add(24*time.Hour)); err != nil {
		return model.LoginResponse{}, "", err
	}
	return model.LoginResponse{Authenticated: true}, base64.RawURLEncoding.EncodeToString(token[:]), nil
}
