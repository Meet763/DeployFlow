package workspaces

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"deployflow/backend/internal/identity"
	"deployflow/backend/internal/platform/httpapi"
	"deployflow/backend/internal/workspaces/model"
	"deployflow/backend/internal/workspaces/repository"
)

type Handler struct{ Repository repository.Postgres }

func (h Handler) List(w http.ResponseWriter, r *http.Request) {
	rows, err := h.Repository.List(r.Context(), identity.UserID(r.Context()))
	if err != nil {
		httpapi.Fail(w, 503, httpapi.Failure{Code: "unavailable", Message: "Unable to load workspaces."})
		return
	}
	result := []model.Workspace{}
	for _, row := range rows {
		result = append(result, model.Workspace{ID: row.ID, Name: row.Name, Role: row.Role})
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Workspaces loaded.", Result: result})
}

func (h Handler) Create(w http.ResponseWriter, r *http.Request) {
	var request model.CreateRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		httpapi.Fail(w, 400, httpapi.Failure{Code: "invalid_json", Message: "Invalid workspace request."})
		return
	}
	if decoder.Decode(new(any)) != io.EOF {
		httpapi.Fail(w, 400, httpapi.Failure{Code: "invalid_json", Message: "Send one JSON object."})
		return
	}
	request.Name = strings.TrimSpace(request.Name)
	if request.Name == "" || utf8.RuneCountInString(request.Name) > 100 {
		httpapi.Fail(w, 422, httpapi.Failure{Code: "invalid_name", Message: "Use a workspace name of 1 to 100 characters."})
		return
	}
	row, err := h.Repository.Create(r.Context(), identity.UserID(r.Context()), request.Name)
	if err != nil {
		httpapi.Fail(w, 503, httpapi.Failure{Code: "unavailable", Message: "Unable to create workspace."})
		return
	}
	httpapi.Write(w, 201, httpapi.Response{Message: "Workspace created.", Result: model.Workspace{ID: row.ID, Name: row.Name, Role: row.Role}})
}
