// Package linksnap is the official Go SDK for LinkSnap.
package linksnap

import "fmt"

// Error is the single error type returned by every operation in this
// package. Wraps an opaque code plus a message and the HTTP status (zero
// when not transport-derived) so callers can branch on well-defined
// reasons without matching strings. Mirrors the Node SDK's
// `LinkSnapError` (which re-exports `@forjio/sdk`'s `ApiError`).
type Error struct {
	Code      string
	Message   string
	Status    int
	RequestID string
	Details   map[string]any
}

func (e *Error) Error() string {
	if e.Status > 0 {
		return fmt.Sprintf("linksnap: %s: %s (status %d)", e.Code, e.Message, e.Status)
	}
	return fmt.Sprintf("linksnap: %s: %s", e.Code, e.Message)
}

func newErr(code, message string) *Error {
	return &Error{Code: code, Message: message}
}

func newHTTPErr(code, message string, status int) *Error {
	return &Error{Code: code, Message: message, Status: status}
}
