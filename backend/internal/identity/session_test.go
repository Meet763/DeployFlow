package identity

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSessionHash(t *testing.T) {
	token := bytes.Repeat([]byte{5}, 32)
	expected := sha256.Sum256(token)
	request := httptest.NewRequest("GET", "/api/v1/me", nil)
	request.AddCookie(&http.Cookie{Name: "deployflow_session", Value: base64.RawURLEncoding.EncodeToString(token)})
	hash, err := sessionHash(request)
	if err != nil || !bytes.Equal(hash, expected[:]) {
		t.Fatal("session cookie did not match the stored token hash")
	}
	for _, value := range []string{"", "invalid!", base64.RawURLEncoding.EncodeToString(token[:12])} {
		request := httptest.NewRequest("GET", "/api/v1/me", nil)
		request.AddCookie(&http.Cookie{Name: "deployflow_session", Value: value})
		if _, err := sessionHash(request); err == nil {
			t.Fatal("accepted invalid session")
		}
	}
}
