package operations

import (
	"net/http"
	"deployflow/backend/internal/identity"
	"deployflow/backend/internal/platform/httpapi"
	"regexp"
	"strings"
)

var keyPattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,63}$`)

func (h Handler) Settings(w http.ResponseWriter, r *http.Request) {
	wid, ok := id(w, r, "workspace")
	if !ok {
		return
	}
	v, err := h.Repository.Settings(r.Context(), identity.UserID(r.Context()), wid)
	if err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Settings loaded.", Result: v})
}
func (h Handler) UpdateSettings(w http.ResponseWriter, r *http.Request) {
	wid, ok := id(w, r, "workspace")
	if !ok {
		return
	}
	var v struct {
		Version             int64 `json:"version"`
		TrashRetentionDays  int   `json:"trash_retention_days"`
		BackupRetentionDays int   `json:"backup_retention_days"`
	}
	if !decode(w, r, &v) {
		return
	}
	result, err := h.Repository.UpdateSettings(r.Context(), identity.UserID(r.Context()), wid, v.Version, v.TrashRetentionDays, v.BackupRetentionDays)
	if err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Settings saved.", Result: result})
}
func (h Handler) Credentials(w http.ResponseWriter, r *http.Request) {
	wid, ok := id(w, r, "workspace")
	if !ok {
		return
	}
	rows, err := h.Repository.Credentials(r.Context(), identity.UserID(r.Context()), wid)
	if err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Credential references loaded.", Result: rows})
}
func (h Handler) AddCredential(w http.ResponseWriter, r *http.Request) {
	wid, ok := id(w, r, "workspace")
	if !ok {
		return
	}
	var v struct {
		Name     string `json:"name"`
		Purpose  string `json:"purpose"`
		AgentKey string `json:"agent_key"`
	}
	if !decode(w, r, &v) {
		return
	}
	if len(strings.TrimSpace(v.Name)) < 1 || len(v.Name) > 100 || !keyPattern.MatchString(v.AgentKey) || (v.Purpose != "database" && v.Purpose != "registry" && v.Purpose != "backup_storage" && v.Purpose != "application") {
		fail(w, 422, "invalid_reference", "Invalid credential reference.")
		return
	}
	result, err := h.Repository.AddCredential(r.Context(), identity.UserID(r.Context()), wid, v.Name, v.Purpose, v.AgentKey)
	if err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 201, httpapi.Response{Message: "Credential reference added.", Result: result})
}
func (h Handler) RevokeCredential(w http.ResponseWriter, r *http.Request) {
	wid, ok := id(w, r, "workspace")
	if !ok {
		return
	}
	cid, ok := id(w, r, "credential")
	if !ok {
		return
	}
	var v struct {
		Confirmed bool `json:"confirmed"`
	}
	if !decode(w, r, &v) {
		return
	}
	if !v.Confirmed {
		fail(w, 422, "confirmation_required", "Confirm credential reference revocation.")
		return
	}
	if err := h.Repository.RevokeCredential(r.Context(), identity.UserID(r.Context()), wid, cid); err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Credential reference revoked.", Result: map[string]bool{"revoked": true}})
}
func (h Handler) Audit(w http.ResponseWriter, r *http.Request) {
	wid, ok := id(w, r, "workspace")
	if !ok {
		return
	}
	rows, err := h.Repository.Audits(r.Context(), identity.UserID(r.Context()), wid)
	if err != nil {
		problem(w, err)
		return
	}
	httpapi.Write(w, 200, httpapi.Response{Message: "Audit loaded.", Result: rows})
}
