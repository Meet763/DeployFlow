package httpapi

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
)

type PublicError struct {
	Code string `json:"code"`
}
type Response struct {
	Message string       `json:"message"`
	Result  any          `json:"result"`
	Error   *PublicError `json:"error,omitempty"`
}
type Envelope struct {
	Status    int    `json:"status_code"`
	RequestID string `json:"request_id"`
	Response
}

func Write(w http.ResponseWriter, status int, body Response) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		panic(err)
	}
	requestID := hex.EncodeToString(id[:])
	w.Header().Set("X-Request-ID", requestID)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(Envelope{Status: status, RequestID: requestID, Response: body})
}

type Failure struct{ Code, Message string }

func Fail(w http.ResponseWriter, status int, f Failure) {
	Write(w, status, Response{Message: f.Message, Error: &PublicError{Code: f.Code}})
}
