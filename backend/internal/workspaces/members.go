package workspaces

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	"deployflow/backend/internal/identity"
	"deployflow/backend/internal/platform/httpapi"
	"deployflow/backend/internal/workspaces/model"
	"deployflow/backend/internal/workspaces/repository"
)

func memberWorkspaceID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("workspace"), 10, 64)
	if err != nil || id < 1 {
		httpapi.Fail(w, 400, httpapi.Failure{Code: "invalid_workspace", Message: "Invalid workspace."})
		return 0, false
	}
	return id, true
}

func memberError(w http.ResponseWriter, err error) {
	var postgres *pgconn.PgError
	switch {
	case errors.Is(err, repository.ErrForbidden):
		httpapi.Fail(w, 403, httpapi.Failure{Code: "forbidden", Message: "Workspace access denied."})
	case errors.Is(err, repository.ErrOwnerProtected):
		httpapi.Fail(w, 409, httpapi.Failure{Code: "owner_protected", Message: "The workspace Owner cannot be removed."})
	case errors.Is(err, repository.ErrUserMissing):
		httpapi.Fail(w, 404, httpapi.Failure{Code: "account_missing", Message: "Account or membership not found."})
	case errors.As(err, &postgres) && postgres.Code == "23505":
		httpapi.Fail(w, 409, httpapi.Failure{Code: "member_exists", Message: "This user already belongs to the workspace."})
	default:
		httpapi.Fail(w, 503, httpapi.Failure{Code: "unavailable", Message: "Membership service unavailable."})
	}
}

func (h Handler) ListMembers(w http.ResponseWriter, r *http.Request) {
	wid, ok := memberWorkspaceID(w, r)
	if !ok {
		return
	}
	rows, err := h.Repository.ListMembers(r.Context(), identity.UserID(r.Context()), wid)
	if err != nil {
		memberError(w, err)
		return
	}
	result := []model.MemberResponse{}
	for _, row := range rows {
		result = append(result, model.MemberResponse{UserID: row.UserID, Email: row.Email, Role: row.Role})
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Members loaded.", Result: result})
}

func (h Handler) AddMember(w http.ResponseWriter, r *http.Request) {
	wid, ok := memberWorkspaceID(w, r)
	if !ok {
		return
	}
	var request model.AddMemberRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&request) != nil || decoder.Decode(new(any)) != io.EOF {
		httpapi.Fail(w, 400, httpapi.Failure{Code: "invalid_json", Message: "Invalid member request."})
		return
	}
	request.Email = strings.ToLower(strings.TrimSpace(request.Email))
	address, err := mail.ParseAddress(request.Email)
	if err != nil || address.Address != request.Email || len(request.Email) > 254 || request.Role != "member" && request.Role != "admin" {
		httpapi.Fail(w, 422, httpapi.Failure{Code: "invalid_member", Message: "Enter an existing account email and a valid role."})
		return
	}
	row, err := h.Repository.AddMember(r.Context(), identity.UserID(r.Context()), wid, request.Email, request.Role)
	if err != nil {
		memberError(w, err)
		return
	}
	httpapi.Write(w, 201, httpapi.Response{Message: "Member added.", Result: model.MemberResponse{UserID: row.UserID, Email: row.Email, Role: row.Role}})
}

func (h Handler) RemoveMember(w http.ResponseWriter, r *http.Request) {
	wid, ok := memberWorkspaceID(w, r)
	if !ok {
		return
	}
	target, err := strconv.ParseInt(r.PathValue("user"), 10, 64)
	if err != nil || target < 1 {
		httpapi.Fail(w, 400, httpapi.Failure{Code: "invalid_member", Message: "Invalid member."})
		return
	}
	if err := h.Repository.RemoveMember(r.Context(), identity.UserID(r.Context()), wid, target); err != nil {
		memberError(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Member removed.", Result: map[string]bool{"removed": true}})
}
