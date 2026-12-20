package identity

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
	"deployflow/backend/internal/identity/repository"
	"deployflow/backend/internal/platform/httpapi"
)

type recorder struct{ rows []repository.PendingUser }

func (r *recorder) CreatePending(_ context.Context, row repository.PendingUser) error {
	r.rows = append(r.rows, row)
	return nil
}

func TestSignup(t *testing.T) {
	store := new(recorder)
	service := Service{Users: store}
	for _, tc := range []struct {
		body   string
		status int
	}{
		{`{"email":"USER@example.com","password":"a long test password"}`, 202},
		{`{"email":"bad","password":"short"}`, 422},
		{`{} {}`, 400},
		{strings.Repeat(" ", 8193), 413},
	} {
		r := httptest.NewRequest("POST", "/api/v1/auth/signup", strings.NewReader(tc.body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		service.HandleSignup(w, r)
		var body httpapi.Envelope
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if w.Code != tc.status || body.Status != w.Code || body.RequestID == "" {
			t.Fatalf("unexpected response %v", body)
		}
	}
	if len(store.rows) != 1 {
		t.Fatalf("got %d writes", len(store.rows))
	}
	row := store.rows[0]
	if row.Email != "user@example.com" || bcrypt.CompareHashAndPassword([]byte(row.PasswordHash), []byte("a long test password")) != nil {
		t.Fatal("invalid stored credentials")
	}
}
