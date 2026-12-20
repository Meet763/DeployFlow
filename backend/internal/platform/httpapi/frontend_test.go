package httpapi

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestFrontend(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("app shell"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "app.js"), []byte("asset"), 0600); err != nil {
		t.Fatal(err)
	}
	h := Frontend(dir)
	for _, tc := range []struct {
		path   string
		status int
		body   string
	}{
		{"/", 200, "app shell"}, {"/workspaces/1", 200, "app shell"}, {"/assets/app.js", 200, "asset"}, {"/assets/missing.js", 404, ""}, {"/api/v1/missing", 404, ""},
	} {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if r.Code != tc.status {
			t.Errorf("%s: status %d, want %d", tc.path, r.Code, tc.status)
		}
		if tc.body != "" && r.Body.String() != tc.body {
			t.Errorf("%s: body %q", tc.path, r.Body.String())
		}
	}
}
