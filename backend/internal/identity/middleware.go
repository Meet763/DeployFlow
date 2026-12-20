package identity

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"mime"
	"net/http"
	"net/url"
	"os"
	"deployflow/backend/internal/platform/httpapi"
	"strconv"
	"strings"
)

type userKey struct{}

func UserID(ctx context.Context) int64 {
	id, _ := ctx.Value(userKey{}).(int64)
	return id
}

func (s Service) RequireUser(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			origin, err := url.Parse(r.Header.Get("Origin"))
			media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			allowedOrigin := os.Getenv("WEB_ORIGIN")
			if allowedOrigin == "" {
				allowedOrigin = "http://localhost:5173"
			}
			sameOrigin := origin.Host == r.Host && (origin.Scheme == "http" || origin.Scheme == "https")
			if err != nil || (!sameOrigin && r.Header.Get("Origin") != allowedOrigin) || media != "application/json" {
				httpapi.Fail(w, 403, httpapi.Failure{Code: "invalid_origin", Message: "Request origin or content type is not allowed."})
				return
			}
		}
		if raw := r.PathValue("workspace"); raw != "" && s.WorkspaceAvailable != nil && !strings.HasPrefix(r.URL.Path, "/api/v1/admin/") {
			workspaceID, parseErr := strconv.ParseInt(raw, 10, 64)
			if parseErr != nil || workspaceID < 1 {
				httpapi.Fail(w, 400, httpapi.Failure{Code: "invalid_workspace", Message: "Invalid workspace."})
				return
			}
			available, checkErr := s.WorkspaceAvailable(r.Context(), workspaceID)
			if checkErr != nil {
				httpapi.Fail(w, 503, httpapi.Failure{Code: "unavailable", Message: "Workspace service unavailable."})
				return
			}
			if !available {
				httpapi.Fail(w, 403, httpapi.Failure{Code: "workspace_suspended", Message: "Workspace is unavailable."})
				return
			}
		}
		next(w, r.WithContext(context.WithValue(r.Context(), userKey{}, user.ID)))
	})
}
