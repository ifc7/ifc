// Package httperr types unexpected HTTP statuses, so callers can tell an
// authentication failure from an outage after the error has been wrapped.
package httperr

import (
	"errors"
	"fmt"
	"net/http"
)

// StatusError is an unexpected HTTP status. Wrap it to add context:
//
//	fmt.Errorf("error fetching revisions: %w", httperr.Status(resp.StatusCode()))
//
// The message is "HTTP <code>", the same text the CLI printed before the type existed.
type StatusError struct {
	StatusCode int
}

// Status returns a *StatusError for code.
func Status(code int) error {
	return &StatusError{StatusCode: code}
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("HTTP %d", e.StatusCode)
}

// IsAuth reports whether the status means the credentials are missing, invalid or
// lack permission: HTTP 401 or 403.
func (e *StatusError) IsAuth() bool {
	return e.StatusCode == http.StatusUnauthorized || e.StatusCode == http.StatusForbidden
}

// IsUnavailable reports whether the status means the server could not serve the
// request now and a later retry may succeed: HTTP 429 or 5xx.
func (e *StatusError) IsUnavailable() bool {
	return e.StatusCode == http.StatusTooManyRequests || e.StatusCode >= 500
}

// As returns the first *StatusError in err's chain.
func As(err error) (*StatusError, bool) {
	var se *StatusError
	ok := errors.As(err, &se)
	return se, ok
}
