package identity

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"

	"github.com/jackc/pgx/v5"
	"deployflow/backend/internal/identity/model"
	"deployflow/backend/internal/platform/httpapi"
)

func sessionHash(r *http.Request) ([]byte, error) {
	cookie, err := r.Cookie("deployflow_session")
	if err != nil {
		return nil, err
	}
	token, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil || len(token) != 32 {
		return nil, errors.New("invalid session")
	}
	hash := sha256.Sum256(token)
	return hash[:], nil
}

func (s Service) HandleMe(w http.ResponseWriter, r *http.Request) {
	hash, err := sessionHash(r)
	if err != nil {
		httpapi.Fail(w, 401, httpapi.Failure{Code: "unauthenticated", Message: "Please sign in."})
		return
	}
	user, err := s.Credentials.SessionUser(r.Context(), hash)
	if errors.Is(err, pgx.ErrNoRows) {
		httpapi.Fail(w, 401, httpapi.Failure{Code: "unauthenticated", Message: "Please sign in."})
		return
	}
	if err != nil {
		httpapi.Fail(w, 503, httpapi.Failure{Code: "unavailable", Message: "Account service unavailable."})
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Account loaded.", Result: model.SessionResponse{ID: user.ID, Email: user.Email}})
}

func (s Service) HandleLogout(w http.ResponseWriter, r *http.Request) {
	origin, err := url.Parse(r.Header.Get("Origin"))
	if err != nil || origin.Host != r.Host {
		httpapi.Fail(w, 403, httpapi.Failure{Code: "invalid_origin", Message: "Request origin is not allowed."})
		return
	}
	hash, err := sessionHash(r)
	if err == nil {
		if err := s.Credentials.DeleteSession(r.Context(), hash); err != nil {
			httpapi.Fail(w, 503, httpapi.Failure{Code: "unavailable", Message: "Unable to sign out."})
			return
		}
	}
	http.SetCookie(w, &http.Cookie{Name: "deployflow_session", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	httpapi.Write(w, 200, httpapi.Response{Message: "Signed out."})
}
