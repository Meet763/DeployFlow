package projects

import (
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5/pgconn"
	"io"
	"net/http"
	"deployflow/backend/internal/identity"
	"deployflow/backend/internal/platform/httpapi"
	"deployflow/backend/internal/projects/model"
	"deployflow/backend/internal/projects/repository"
	"strconv"
	"strings"
	"unicode/utf8"
)

type Handler struct{ Repository repository.Postgres }

func projectError(w http.ResponseWriter, err error) {
	var postgres *pgconn.PgError
	if errors.Is(err, repository.ErrForbidden) {
		httpapi.Fail(w, 403, httpapi.Failure{Code: "forbidden", Message: "Workspace access denied."})
	} else if errors.As(err, &postgres) && postgres.Code == "23505" {
		httpapi.Fail(w, 409, httpapi.Failure{Code: "duplicate_name", Message: "This name already exists in the selected project or workspace."})
	} else {
		httpapi.Fail(w, 503, httpapi.Failure{Code: "unavailable", Message: "Project service unavailable."})
	}
}

func workspaceID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("workspace"), 10, 64)
	if err != nil || id < 1 {
		httpapi.Fail(w, 400, httpapi.Failure{Code: "invalid_workspace", Message: "Invalid workspace."})
		return 0, false
	}
	return id, true
}

func (h Handler) List(w http.ResponseWriter, r *http.Request) {
	id, ok := workspaceID(w, r)
	if !ok {
		return
	}
	rows, err := h.Repository.List(r.Context(), identity.UserID(r.Context()), id)
	if err != nil {
		projectError(w, err)
		return
	}
	result := []model.ProjectResponse{}
	for _, row := range rows {
		result = append(result, model.ProjectResponse{ID: row.ID, Name: row.Name})
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Projects loaded.", Result: result})
}

func (h Handler) Create(w http.ResponseWriter, r *http.Request) {
	id, ok := workspaceID(w, r)
	if !ok {
		return
	}
	var request model.CreateProjectRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&request) != nil || decoder.Decode(new(any)) != io.EOF {
		httpapi.Fail(w, 400, httpapi.Failure{Code: "invalid_json", Message: "Invalid project request."})
		return
	}
	request.Name = strings.TrimSpace(request.Name)
	if request.Name == "" || utf8.RuneCountInString(request.Name) > 100 {
		httpapi.Fail(w, 422, httpapi.Failure{Code: "invalid_name", Message: "Use a project name of 1 to 100 characters."})
		return
	}
	row, err := h.Repository.Create(r.Context(), repository.CreateParams{UserID: identity.UserID(r.Context()), WorkspaceID: id, Name: request.Name})
	if err != nil {
		projectError(w, err)
		return
	}
	httpapi.Write(w, 201, httpapi.Response{Message: "Project created with a staging environment.", Result: model.ProjectResponse{ID: row.ID, Name: row.Name}})
}

func projectID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("project"), 10, 64)
	if err != nil || id < 1 {
		httpapi.Fail(w, 400, httpapi.Failure{Code: "invalid_project", Message: "Invalid project."})
		return 0, false
	}
	return id, true
}

func (h Handler) ListEnvironments(w http.ResponseWriter, r *http.Request) {
	wid, ok := workspaceID(w, r)
	if !ok {
		return
	}
	pid, ok := projectID(w, r)
	if !ok {
		return
	}
	rows, err := h.Repository.ListEnvironments(r.Context(), identity.UserID(r.Context()), wid, pid)
	if err != nil {
		projectError(w, err)
		return
	}
	result := []model.EnvironmentResponse{}
	for _, row := range rows {
		result = append(result, model.EnvironmentResponse{ID: row.ID, Name: row.Name})
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Environments loaded.", Result: result})
}

func (h Handler) CreateEnvironment(w http.ResponseWriter, r *http.Request) {
	wid, ok := workspaceID(w, r)
	if !ok {
		return
	}
	pid, ok := projectID(w, r)
	if !ok {
		return
	}
	var request model.CreateEnvironmentRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&request) != nil || decoder.Decode(new(any)) != io.EOF {
		httpapi.Fail(w, 400, httpapi.Failure{Code: "invalid_json", Message: "Invalid environment request."})
		return
	}
	request.Name = strings.TrimSpace(request.Name)
	if request.Name == "" || utf8.RuneCountInString(request.Name) > 100 {
		httpapi.Fail(w, 422, httpapi.Failure{Code: "invalid_name", Message: "Use an environment name of 1 to 100 characters."})
		return
	}
	row, err := h.Repository.CreateEnvironment(r.Context(), repository.CreateParams{UserID: identity.UserID(r.Context()), WorkspaceID: wid, Name: request.Name}, pid)
	if err != nil {
		projectError(w, err)
		return
	}
	httpapi.Write(w, 201, httpapi.Response{Message: "Environment created.", Result: model.EnvironmentResponse{ID: row.ID, Name: row.Name}})
}

func (h Handler) RenameProject(w http.ResponseWriter, r *http.Request) {
	wid, ok := workspaceID(w, r)
	if !ok {
		return
	}
	pid, ok := projectID(w, r)
	if !ok {
		return
	}
	var request model.CreateProjectRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&request) != nil || decoder.Decode(new(any)) != io.EOF {
		httpapi.Fail(w, 400, httpapi.Failure{Code: "invalid_json", Message: "Invalid project request."})
		return
	}
	request.Name = strings.TrimSpace(request.Name)
	if request.Name == "" || utf8.RuneCountInString(request.Name) > 100 {
		httpapi.Fail(w, 422, httpapi.Failure{Code: "invalid_name", Message: "Use a project name of 1 to 100 characters."})
		return
	}
	row, err := h.Repository.RenameProject(r.Context(), repository.CreateParams{UserID: identity.UserID(r.Context()), WorkspaceID: wid, Name: request.Name}, pid)
	if err != nil {
		projectError(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Project updated.", Result: model.ProjectResponse{ID: row.ID, Name: row.Name}})
}

func (h Handler) RenameEnvironment(w http.ResponseWriter, r *http.Request) {
	wid, ok := workspaceID(w, r)
	if !ok {
		return
	}
	pid, ok := projectID(w, r)
	if !ok {
		return
	}
	eid, err := strconv.ParseInt(r.PathValue("environment"), 10, 64)
	if err != nil || eid < 1 {
		httpapi.Fail(w, 400, httpapi.Failure{Code: "invalid_environment", Message: "Invalid environment."})
		return
	}
	var request model.CreateEnvironmentRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&request) != nil || decoder.Decode(new(any)) != io.EOF {
		httpapi.Fail(w, 400, httpapi.Failure{Code: "invalid_json", Message: "Invalid environment request."})
		return
	}
	request.Name = strings.TrimSpace(request.Name)
	if request.Name == "" || utf8.RuneCountInString(request.Name) > 100 {
		httpapi.Fail(w, 422, httpapi.Failure{Code: "invalid_name", Message: "Use an environment name of 1 to 100 characters."})
		return
	}
	row, err := h.Repository.RenameEnvironment(r.Context(), repository.CreateParams{UserID: identity.UserID(r.Context()), WorkspaceID: wid, Name: request.Name}, pid, eid)
	if err != nil {
		projectError(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Environment updated.", Result: model.EnvironmentResponse{ID: row.ID, Name: row.Name}})
}
