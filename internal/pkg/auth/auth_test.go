package auth_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ifc7/ifc/internal/pkg/auth"
	"github.com/ifc7/ifc/internal/ui"
)

func TestMain(m *testing.M) {
	// run from project root
	_, filename, _, _ := runtime.Caller(0)
	dir := path.Join(path.Dir(filename), "../../..")
	err := os.Chdir(dir)
	if err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

func testCredentialStore(t *testing.T) *auth.FileCredentialStore {
	t.Helper()
	return auth.NewFileCredentialStoreAt(filepath.Join(t.TempDir(), "ifc", "credentials.json"))
}

func TestCredentialClient_Login(t *testing.T) {
	t.Skip("skipping test because it requires user interaction")
	client, err := auth.NewCredentialsService()
	if err != nil {
		t.Fatal(err)
	}
	if client == nil {
		t.Fatal("client is nil")
	}
	err = client.Login(t.Context())
	if err != nil {
		t.Fatal(fmt.Errorf("failed to login: %w", err))
	}
	if client.Credentials == nil {
		t.Fatal("credentials are nil")
	}
	if client.Credentials.AccessToken == "" {
		t.Fatal("access token is empty")
	}
	if client.Credentials.RefreshToken == nil {
		t.Fatal("refresh token is nil")
	}
	if *client.Credentials.RefreshToken == "" {
		t.Fatal("refresh token is empty")
	}
	if client.Credentials.ExpiresAt.IsZero() {
		t.Fatal("expiration time is zero")
	}
	err = client.RefreshTokens(t.Context())
	if err != nil {
		t.Fatal(fmt.Errorf("failed to refresh tokens: %w", err))
	}
	if client.Credentials == nil {
		t.Fatal("refresh: credentials are nil")
	}
	if client.Credentials.AccessToken == "" {
		t.Fatal("refresh: access token is empty")
	}
	if client.Credentials.RefreshToken == nil {
		t.Fatal("refresh: refresh token is nil")
	}
	if *client.Credentials.RefreshToken == "" {
		t.Fatal("refresh: refresh token is empty")
	}
	if client.Credentials.ExpiresAt.IsZero() {
		t.Fatal("refresh: expiration time is zero")
	}
}

// The URL and code are for a person, so login keeps stdout empty and colors them
// for stderr.
func TestCredentialClient_LoginTalksOnStderr(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("device_code") == "" {
			_, _ = w.Write([]byte(`{"device_code":"dev","user_code":"ABCD-1234","interval":1,"expires_in":60,
				"verification_uri":"https://example.com/d","verification_uri_complete":"https://example.com/d?c=1"}`))
			return
		}
		_, _ = w.Write([]byte(`{"access_token":"tok","expires_in":60,"token_type":"Bearer"}`))
	}))
	t.Cleanup(srv.Close)
	service, err := auth.NewCredentialsService(auth.WithCredentialStore(testCredentialStore(t)))
	if err != nil {
		t.Fatal(err)
	}
	if service.ClientWithResponses, err = auth.NewClientWithResponses(srv.URL); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"NO_COLOR", "FORCE_COLOR", "CLICOLOR_FORCE"} {
		t.Setenv(k, "")
	}

	dir := t.TempDir()
	outFile, err := os.Create(filepath.Join(dir, "stdout"))
	if err != nil {
		t.Fatal(err)
	}
	errFile, err := os.Create(filepath.Join(dir, "stderr"))
	if err != nil {
		t.Fatal(err)
	}
	origOut, origErr, origTerminal := os.Stdout, os.Stderr, ui.IsTerminal
	os.Stdout, os.Stderr = outFile, errFile
	ui.IsTerminal = func(w io.Writer) bool { return w == io.Writer(outFile) } // like "ifc login 2> log"
	err = service.Login(t.Context())
	os.Stdout, os.Stderr, ui.IsTerminal = origOut, origErr, origTerminal
	_ = outFile.Close()
	_ = errFile.Close()
	if err != nil {
		t.Fatal(err)
	}

	stdout, _ := os.ReadFile(outFile.Name())
	stderr, _ := os.ReadFile(errFile.Name())
	if len(stdout) != 0 {
		t.Errorf("stdout = %q, want it empty", stdout)
	}
	for _, want := range []string{"Login", "https://example.com/d?c=1", "ABCD-1234", "Waiting for authorization..."} {
		if !strings.Contains(string(stderr), want) {
			t.Errorf("stderr is missing %q:\n%s", want, stderr)
		}
	}
	if strings.Contains(string(stderr), "\x1b[") {
		t.Errorf("color codes in a redirected stderr: %q", stderr)
	}
}

func TestReadCredentials(t *testing.T) {
	store := testCredentialStore(t)
	refresh := "refresh-token"
	want := &auth.Credentials{
		AccessToken:  "access-token",
		ExpiresAt:    time.Date(2026, 6, 27, 12, 0, 0, 0, time.UTC),
		RefreshToken: &refresh,
	}
	if err := store.Write(want); err != nil {
		t.Fatalf("store.Write() error = %v", err)
	}

	service, err := auth.NewCredentialsService(auth.WithCredentialStore(store))
	if err != nil {
		t.Fatalf("NewCredentialsService() error = %v", err)
	}
	if err := service.ReadCredentials(); err != nil {
		t.Fatalf("ReadCredentials() error = %v", err)
	}
	if service.Credentials == nil {
		t.Fatal("Credentials is nil")
	}
	if service.Credentials.AccessToken != want.AccessToken {
		t.Errorf("AccessToken = %q, want %q", service.Credentials.AccessToken, want.AccessToken)
	}
	if service.Credentials.RefreshToken == nil || *service.Credentials.RefreshToken != refresh {
		t.Errorf("RefreshToken = %v, want %q", service.Credentials.RefreshToken, refresh)
	}
}

func TestWriteCredentials(t *testing.T) {
	store := testCredentialStore(t)
	refresh := "refresh-token"

	service, err := auth.NewCredentialsService(auth.WithCredentialStore(store))
	if err != nil {
		t.Fatalf("NewCredentialsService() error = %v", err)
	}
	service.Credentials = &auth.Credentials{
		AccessToken:  "access-token",
		ExpiresAt:    time.Date(2026, 6, 27, 12, 0, 0, 0, time.UTC),
		RefreshToken: &refresh,
	}
	if err := service.WriteCredentials(); err != nil {
		t.Fatalf("WriteCredentials() error = %v", err)
	}

	got, err := store.Read()
	if err != nil {
		t.Fatalf("store.Read() error = %v", err)
	}
	if got.AccessToken != service.Credentials.AccessToken {
		t.Errorf("AccessToken = %q, want %q", got.AccessToken, service.Credentials.AccessToken)
	}
}

func TestReadCredentials_NotFound(t *testing.T) {
	store := testCredentialStore(t)

	service, err := auth.NewCredentialsService(auth.WithCredentialStore(store))
	if err != nil {
		t.Fatalf("NewCredentialsService() error = %v", err)
	}
	err = service.ReadCredentials()
	if err == nil {
		t.Fatal("ReadCredentials() error = nil, want error")
	}
}
