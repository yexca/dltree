// Package httpx holds the JSON response and error helpers every handler
// shares. Error bodies are {"error":{"code":"...","message":"..."}} on both
// the Admin API and the Work Index API.
package httpx

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
)

// Error is an error with an HTTP status and a stable code. Message is shown
// to clients: never put paths, tokens, or passwords in it.
type Error struct {
	Status  int
	Code    string
	Message string
	// RetryAfter, when above zero, is sent as the Retry-After header in seconds.
	RetryAfter int
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// NewError returns an *Error.
func NewError(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

// Common errors.
func BadRequest(message string) *Error {
	return NewError(http.StatusBadRequest, "invalid_request", message)
}
func NotFound(message string) *Error { return NewError(http.StatusNotFound, "not_found", message) }

// BadRequestFrom turns a validation error into a 400 whose message is the
// error's text as a sentence: the first letter upper-case and a final period.
// The text is shown to clients, so err must not carry paths or secrets.
func BadRequestFrom(err error) *Error {
	msg := err.Error()
	if msg != "" {
		msg = strings.ToUpper(msg[:1]) + msg[1:]
	}
	return BadRequest(msg + ".")
}

// WriteJSON writes v as JSON with the given status.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		slog.Debug("write json response", "err", err)
	}
}

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// WriteError writes err in the shared error shape. An *Error (also wrapped)
// keeps its status and code; anything else is logged and sent as a 500
// "internal" without its text.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	var he *Error
	if !errors.As(err, &he) {
		slog.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
		he = NewError(http.StatusInternalServerError, "internal", "Internal server error.")
	}
	if he.RetryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(he.RetryAfter))
	}
	WriteJSON(w, he.Status, errorBody{Error: errorDetail{Code: he.Code, Message: he.Message}})
}

// DecodeJSON decodes a JSON request body of at most maxBytes into dst and
// rejects unknown fields and trailing data. Failures are invalid_request.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any, maxBytes int64) error {
	body := http.MaxBytesReader(w, r.Body, maxBytes)
	dec := json.NewDecoder(body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return NewError(http.StatusRequestEntityTooLarge, "payload_too_large", "Request body is too large.")
		}
		return BadRequest("Request body is not valid JSON for this endpoint.")
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return BadRequest("Request body has trailing data.")
	}
	return nil
}
