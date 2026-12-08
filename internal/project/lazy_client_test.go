package project

import (
	"errors"
	"os"
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/ifc7/ifc/internal"
	"github.com/ifc7/ifc/internal/client"
	"github.com/ifc7/ifc/pkg/governance/check"
)

func isolateCredentials(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv(internal.EnvToken, "")
}

func TestProject_LazyClient(t *testing.T) {
	const specYAML = "openapi: 3.0.0\ninfo:\n  title: pets\n  version: 1.0.0\npaths: {}\n"

	t.Run("local operations succeed without credentials or valid hub URL", func(t *testing.T) {
		isolateCredentials(t)
		t.Setenv(internal.EnvHubURL, "not-a-valid-url")
		t.Chdir(t.TempDir())

		if err := os.WriteFile("api.yaml", []byte(specYAML), 0o644); err != nil {
			t.Fatal(err)
		}

		proj, err := New()
		if err != nil {
			t.Fatalf("New() failed: %v", err)
		}
		if proj.client != nil {
			t.Fatal("expected client to remain nil after New()")
		}
		if err := proj.Initialize(); err != nil {
			t.Fatalf("Initialize() failed: %v", err)
		}
		if err := proj.Add(t.Context(), AddParams{Name: "pets", Path: "api.yaml", NonInteractive: true}); err != nil {
			t.Fatalf("Add() failed: %v", err)
		}
		if err := proj.Write(); err != nil {
			t.Fatalf("Write() failed: %v", err)
		}

		loaded, err := Load()
		if err != nil {
			t.Fatalf("Load() failed: %v", err)
		}
		if loaded.client != nil {
			t.Fatal("expected client to remain nil after Load()")
		}
		if _, err := loaded.Status(t.Context()); err != nil {
			t.Fatalf("Status() failed: %v", err)
		}
		targets, err := loaded.ResolveCheckTargets(nil)
		if err != nil {
			t.Fatalf("ResolveCheckTargets() failed: %v", err)
		}
		if len(targets) != 1 {
			t.Fatalf("expected 1 check target, got %d", len(targets))
		}
		rep := loaded.Check(t.Context(), targets[0], check.Policy{}, PolicyDefault, CheckOptions{})
		if rep.Error != "" {
			t.Fatalf("local Check() failed: %s", rep.Error)
		}
		if loaded.client != nil {
			t.Fatal("expected client to remain nil after local operations")
		}
	})

	t.Run("hub operations return ErrNotLoggedIn without credentials", func(t *testing.T) {
		isolateCredentials(t)
		t.Chdir(t.TempDir())

		proj, err := New()
		if err != nil {
			t.Fatal(err)
		}
		if err := proj.Use(t.Context(), UseParams{Ref: "ifc7.dev/i/acme/pets"}); !errors.Is(err, client.ErrNotLoggedIn) {
			t.Fatalf("Use() error = %v, want ErrNotLoggedIn", err)
		}

		// Concurrent fetch with multiple refs should safely return ErrNotLoggedIn.
		proj.config.Use = []Used{
			{Ref: "ifc7.dev/i/acme/one"},
			{Ref: "ifc7.dev/i/acme/two"},
			{Ref: "ifc7.dev/i/acme/three"},
		}
		if err := proj.Fetch(t.Context(), FetchParams{}); !errors.Is(err, client.ErrNotLoggedIn) {
			t.Fatalf("Fetch() error = %v, want ErrNotLoggedIn", err)
		}
	})

	t.Run("currentUserID preserves ErrTokenRejected", func(t *testing.T) {
		proj, err := projectWithMockClient(t, Config{}, *NewManifest(), func(mock *client.MockClientWithResponsesIfc) {
			mock.EXPECT().CurrentUserID(gomock.Any()).Return("", client.ErrTokenRejected)
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := proj.currentUserID(t.Context()); !errors.Is(err, client.ErrTokenRejected) {
			t.Fatalf("expected ErrTokenRejected, got %v", err)
		}
	})
}
