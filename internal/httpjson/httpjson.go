// Package httpjson reads and writes the JSON bodies of Blueline's local HTTP
// APIs, which report a failure as {"error": message}.
package httpjson

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/auron-labs/mygo/framework/errorreport"
)

// Decode reads the request's JSON body into v, reading at most limit bytes.
// When it cannot, it answers the request itself, 413 for a body over the
// limit and 400 otherwise, and returns false.
func Decode(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(v)
	if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
		Error(w, http.StatusRequestEntityTooLarge, "request body too large")
		return false
	}
	if err != nil {
		Error(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return false
	}
	return true
}

// Write answers with status and v as JSON. A client that has gone misses the
// answer.
func Write(w http.ResponseWriter, status int, v any) {
	raw, err := json.Marshal(v)
	if err != nil {
		errorreport.Capture(fmt.Errorf("encode %T: %w", v, err), "Write", "httpjson")
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(append(raw, '\n'))
}

// Error answers with status and {"error": msg}.
func Error(w http.ResponseWriter, status int, msg string) {
	Write(w, status, map[string]string{"error": msg})
}
