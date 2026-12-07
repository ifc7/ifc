package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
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
