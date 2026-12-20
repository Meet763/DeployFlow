package operations

import (
	"net/http"
	"deployflow/backend/internal/identity"
	"deployflow/backend/internal/platform/httpapi"
)

func (h Handler) PlatformMe(w http.ResponseWriter, r *http.Request) {
	err := h.Repository.Operator(r.Context(), identity.UserID(r.Context()))
	if err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Platform operator verified.", Result: map[string]bool{"operator": true}})
}
func (h Handler) PlatformUsers(w http.ResponseWriter, r *http.Request) {
	rows, err := h.Repository.PlatformUsers(r.Context(), identity.UserID(r.Context()))
	if err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Users loaded.", Result: rows})
}
func (h Handler) PlatformWorkspaces(w http.ResponseWriter, r *http.Request) {
	rows, err := h.Repository.PlatformWorkspaces(r.Context(), identity.UserID(r.Context()))
	if err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Workspaces loaded.", Result: rows})
}
func (h Handler) PlatformHealth(w http.ResponseWriter, r *http.Request) {
	v, err := h.Repository.PlatformStatus(r.Context(), identity.UserID(r.Context()))
	if err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Platform health loaded.", Result: v})
}
func (h Handler) SetUserStatus(w http.ResponseWriter, r *http.Request) {
	target, ok := id(w, r, "user")
	if !ok {
		return
	}
	var v struct {
		Status    string `json:"status"`
		Confirmed bool   `json:"confirmed"`
	}
	if !decode(w, r, &v) {
		return
	}
	if !v.Confirmed {
		fail(w, 422, "confirmation_required", "Confirm account status change.")
		return
	}
	err := h.Repository.SetUserStatus(r.Context(), identity.UserID(r.Context()), target, v.Status)
	if err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Account status changed.", Result: map[string]string{"status": v.Status}})
}
func (h Handler) SetWorkspaceStatus(w http.ResponseWriter, r *http.Request) {
	target, ok := id(w, r, "workspace")
	if !ok {
		return
	}
	var v struct {
		Status    string `json:"status"`
		Confirmed bool   `json:"confirmed"`
	}
	if !decode(w, r, &v) {
		return
	}
	if !v.Confirmed {
		fail(w, 422, "confirmation_required", "Confirm workspace status change.")
		return
	}
	err := h.Repository.SetWorkspaceStatus(r.Context(), identity.UserID(r.Context()), target, v.Status)
	if err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Workspace status changed.", Result: map[string]string{"status": v.Status}})
}
