package httpserver

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
)

// WriteJSON writes v as a JSON response that is never cached.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// WriteError writes the API error shape {code, message, details}.
func WriteError(w http.ResponseWriter, status int, code, message string) {
	WriteJSON(w, status, map[string]any{"code": code, "message": message, "details": map[string]any{}})
}

// DecodeJSON decodes exactly one JSON value of at most max bytes into v.
// Unknown fields and anything after the value but whitespace are refused.
// On failure it has already answered 413 body_too_large or 400
// invalid_request and returns false. It does not check Content-Type.
func DecodeJSON(w http.ResponseWriter, r *http.Request, v any, max int64) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, max))
	dec.DisallowUnknownFields()
	err := dec.Decode(v)
	if err == nil {
		// A second Decode must hit the end: io.EOF after only whitespace.
		if err = dec.Decode(&json.RawMessage{}); err == io.EOF {
			return true
		}
		if err == nil {
			err = errors.New("unexpected data after the JSON value")
		}
	}
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		WriteError(w, http.StatusRequestEntityTooLarge, "body_too_large", fmt.Sprintf("body is larger than %d bytes", max))
		return false
	}
	if err == io.EOF {
		err = errors.New("empty body")
	}
	WriteError(w, http.StatusBadRequest, "invalid_request", "malformed JSON body: "+err.Error())
	return false
}

// ReadJSON is DecodeJSON behind a Content-Type check. Requiring
// application/json also stops cross-site HTML forms, which cannot send it.
// On failure it has answered 415, 413 or 400 and returns false.
func ReadJSON(w http.ResponseWriter, r *http.Request, v any, max int64) bool {
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		WriteError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "send application/json")
		return false
	}
	return DecodeJSON(w, r, v, max)
}
