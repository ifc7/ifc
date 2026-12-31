package auth

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ifc7/ifc/internal/pkg/httperr"
)

func newRefreshTestService(t *testing.T, handler http.HandlerFunc) *CredentialsService {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	refresh := "refresh-token"
	s, err := NewCredentialsService(WithCredentialStore(tempCredentialStore(t)))
	if err != nil {
		t.Fatal(err)
	}
	s.cognitoHost = srv.URL
	s.Credentials = &Credentials{
		AccessToken:  "old",
		ExpiresAt:    time.Now().Add(-time.Hour),
		RefreshToken: &refresh,
	}
	return s
}

// Regression: a failed refresh used to panic with a nil pointer dereference
// when the error response omitted "error" or "error_description".
func TestRefreshTokens_ErrorResponse(t *testing.T) {
	tests := []struct {
		name     string
		body     string
		contains []string
	}{
		{"error and description", `{"error":"invalid_grant","error_description":"token revoked"}`,
			[]string{"status 400", "error=invalid_grant", "description=token revoked"}},
		{"error only", `{"error":"invalid_grant"}`, []string{"status 400", "error=invalid_grant"}},
		{"empty object", `{}`, []string{"status 400"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newRefreshTestService(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(tt.body))
			})
			err := s.RefreshTokens(t.Context())
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			for _, want := range tt.contains {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q missing %q", err, want)
				}
			}
		})
	}
}

// A refused refresh token means the user must log in again; an outage at the
// identity provider does not.
func TestRefreshTokens_ErrorKinds(t *testing.T) {
	tests := []struct {
		status        int
		loginRequired bool
	}{
		{http.StatusBadRequest, true}, // OAuth 2 invalid_grant: expired or revoked
		{http.StatusUnauthorized, true},
		{http.StatusForbidden, true},
		{http.StatusTooManyRequests, false},
		{http.StatusServiceUnavailable, false},
	}
	for _, tt := range tests {
		t.Run(http.StatusText(tt.status), func(t *testing.T) {
			s := newRefreshTestService(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(`{"error":"x"}`))
			})
			err := s.RefreshTokens(t.Context())
			if got := errors.Is(err, ErrLoginRequired); got != tt.loginRequired {
				t.Errorf("errors.Is(%v, ErrLoginRequired) = %v, want %v", err, got, tt.loginRequired)
			}
			se, ok := httperr.As(err)
			if !ok || se.StatusCode != tt.status {
				t.Errorf("err = %v, want it to carry HTTP %d", err, tt.status)
			}
		})
	}
}

func TestRefreshTokens_NoSavedLogin(t *testing.T) {
	s := newRefreshTestService(t, func(http.ResponseWriter, *http.Request) {
		t.Error("no request expected")
	})
	s.Credentials.RefreshToken = nil
	if err := s.RefreshTokens(t.Context()); !errors.Is(err, ErrLoginRequired) {
		t.Errorf("no refresh token: err = %v, want ErrLoginRequired", err)
	}
	s.Credentials = nil
	if err := s.RefreshTokens(t.Context()); !errors.Is(err, ErrLoginRequired) {
		t.Errorf("no credentials: err = %v, want ErrLoginRequired", err)
	}
}
