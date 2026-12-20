package identity

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"strings"

	"deployflow/backend/internal/identity/model"
	"deployflow/backend/internal/platform/httpapi"
)

func (s Service) HandleSignup(w http.ResponseWriter, r *http.Request) {
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		httpapi.Fail(w, 415, httpapi.Failure{Code: "unsupported_media_type", Message: "Send application/json."})
		return
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	decoder.DisallowUnknownFields()
	var request model.SignupRequest
	err := decoder.Decode(&request)
	if err == nil {
		err = decoder.Decode(new(any))
		if err == nil {
			err = errors.New("multiple values")
		} else if err == io.EOF {
			err = nil
		}
	}
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			httpapi.Fail(w, 413, httpapi.Failure{Code: "body_too_large", Message: "Request body too large."})
		} else {
			httpapi.Fail(w, 400, httpapi.Failure{Code: "invalid_json", Message: "Invalid signup JSON."})
		}
		return
	}
	result, err := s.Signup(r.Context(), request)
	if errors.Is(err, ErrInvalidSignup) {
		httpapi.Fail(w, 422, httpapi.Failure{Code: "invalid_signup", Message: err.Error()})
		return
	}
	if err != nil {
		httpapi.Fail(w, 500, httpapi.Failure{Code: "internal_error", Message: "Unable to process signup."})
		return
	}
	httpapi.Write(w, 202, httpapi.Response{Message: "Signup request accepted.", Result: result})
}

func (s Service) HandleLogin(w http.ResponseWriter, r *http.Request) {
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		httpapi.Fail(w, 415, httpapi.Failure{Code: "unsupported_media_type", Message: "Send application/json."})
		return
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	decoder.DisallowUnknownFields()
	var request model.LoginRequest
	if err := decoder.Decode(&request); err != nil {
		httpapi.Fail(w, 400, httpapi.Failure{Code: "invalid_json", Message: "Invalid login JSON."})
		return
	}
	result, token, err := s.Login(r.Context(), request)
	if errors.Is(err, ErrInvalidLogin) {
		httpapi.Fail(w, 401, httpapi.Failure{Code: "invalid_credentials", Message: err.Error()})
		return
	}
	if err != nil {
		httpapi.Fail(w, 500, httpapi.Failure{Code: "internal_error", Message: "Unable to process login."})
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "deployflow_session", Value: token, Path: "/", HttpOnly: true, Secure: r.TLS != nil || strings.HasPrefix(os.Getenv("WEB_ORIGIN"), "https://"), SameSite: http.SameSiteLaxMode, MaxAge: 86400})
	httpapi.Write(w, 200, httpapi.Response{Message: "Signed in.", Result: result})
}
