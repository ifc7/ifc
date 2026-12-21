package project

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"go.uber.org/mock/gomock"

	"github.com/ifc7/ifc/internal/client"
)

func TestPushSession_ResolveOwner(t *testing.T) {
	session := &pushSession{
		user: &client.User{Id: "user_1", Slug: "alice", Name: "Alice"},
		orgs: []client.Organization{
			{Id: "org_1", Slug: "acme", Name: "Acme"},
			{Id: "org_2", Slug: "alice", Name: "Alice Org"},
		},
		choicesLoaded: true,
	}

	tests := []struct {
		name    string
		want    string
		expID   client.InterfaceOwner
		expErr  string
	}{
		{name: "user ID", want: "user_1", expID: "user_1"},
		{name: "org ID", want: "org_1", expID: "org_1"},
		{name: "org slug", want: "acme", expID: "org_1"},
		{name: "@user slug disambiguates user", want: "@alice", expID: "user_1"},
		{name: "ambiguous slug errors", want: "alice", expErr: "ambiguous owner"},
		{name: "unknown @slug errors", want: "@bob", expErr: "unknown owner"},
		{name: "unknown owner lists available", want: "nope", expErr: "unknown owner"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := session.resolveOwner(tc.want)
			if tc.expErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.expErr) {
					t.Fatalf("resolveOwner(%q) err = %v, want substring %q", tc.want, err, tc.expErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("resolveOwner(%q) unexpected err = %v", tc.want, err)
			}
			if got != tc.expID {
				t.Fatalf("resolveOwner(%q) = %q, want %q", tc.want, got, tc.expID)
			}
		})
	}
}

func TestProject_PushCreatesInterfaceWithOwner(t *testing.T) {
	createdIfcID := client.InterfaceId("interface_01new0000000000000000000")
	createdCanon := "/i/acme/new-api"
	createdRevID := "revision_01new00000000000000000000"

	for name, tc := range map[string]struct {
		cfgOwner   string
		flagOwner  string
		expOwnerID client.InterfaceOwner
	}{
		"from flag": {
			flagOwner:  "acme",
			expOwnerID: "org_acme",
		},
		"from config": {
			cfgOwner:   "acme",
			expOwnerID: "org_acme",
		},
		"flag overrides config": {
			cfgOwner:   "acme",
			flagOwner:  "@alice",
			expOwnerID: testUserID,
		},
	} {
		t.Run(name, func(t *testing.T) {
			failOnPrompt(t)
			own := Owned{Name: "new-api", Path: "api/new.yaml", Owner: tc.cfgOwner}
			manifest := Manifest{
				Interfaces: map[string]*ManifestInterface{
					"new-api": {
						Interface: client.Interface{
							Name: "new-api",
							Type: client.OPENAPI,
						},
						Revisions: map[string]*client.InterfaceRevision{
							"local-sha": {
								Id:            "local-sha",
								Checksum:      "local-sha",
								CreatedAt:     time.Date(2026, time.May, 1, 0, 0, 0, 0, time.UTC),
								CreatedBy:     testUserID,
								Specification: "b3BlbmFwaTogMy4wLjAK",
							},
						},
						Releases: map[string]*client.InterfaceRelease{},
					},
				},
			}
			proj, err := projectWithMockClient(t, Config{Own: []Owned{own}}, manifest, func(mock *client.MockClientWithResponsesIfc) {
				mock.EXPECT().GetCurrentUserWithResponse(gomock.Any()).Return(&client.GetCurrentUserResponse{
					HTTPResponse: &http.Response{StatusCode: http.StatusOK},
					JSON200:      &client.User{Id: testUserID, Slug: "alice", Name: "Alice"},
				}, nil).Times(1)
				mock.EXPECT().ListOrganizationsWithResponse(gomock.Any()).Return(&client.ListOrganizationsResponse{
					HTTPResponse: &http.Response{StatusCode: http.StatusOK},
					JSON200:      &[]client.Organization{{Id: "org_acme", Slug: "acme", Name: "Acme"}},
				}, nil).Times(1)
				mock.EXPECT().CreateInterfaceWithResponse(gomock.Any(), gomock.Any()).DoAndReturn(
					func(_ any, body client.CreateInterfaceRequest, _ ...client.RequestEditorFn) (*client.CreateInterfaceResponse, error) {
						if body.Owner != tc.expOwnerID {
							t.Fatalf("CreateInterface owner = %q, want %q", body.Owner, tc.expOwnerID)
						}
						return &client.CreateInterfaceResponse{
							HTTPResponse: &http.Response{StatusCode: http.StatusCreated},
							JSON201: &client.InterfaceDescriptor{
								Id:           createdIfcID,
								Name:         "new-api",
								Slug:         "new-api",
								Owner:        string(tc.expOwnerID),
								CanonicalUrl: createdCanon,
								Type:         client.OPENAPI,
							},
						}, nil
					},
				).Times(1)
				mock.EXPECT().CreateInterfaceRevisionWithResponse(gomock.Any(), gomock.Eq(createdIfcID), gomock.Any()).Return(&client.CreateInterfaceRevisionResponse{
					HTTPResponse: &http.Response{StatusCode: http.StatusCreated},
					JSON201: &client.InterfaceRevisionDescriptor{
						Id:        createdRevID,
						CreatedAt: time.Date(2026, time.May, 2, 0, 0, 0, 0, time.UTC),
					},
				}, nil).Times(1)
			})
			if err != nil {
				t.Fatal(err)
			}
			report, err := proj.Push(t.Context(), PushParams{
				Owner:          tc.flagOwner,
				NonInteractive: true,
			})
			if err != nil {
				t.Fatalf("Push: %v", err)
			}
			if len(report.Interfaces) != 1 || report.Interfaces[0].Status != PushStatusPushed {
				t.Fatalf("unexpected report: %+v", report.Interfaces)
			}
			if report.Interfaces[0].Ref != "ifc7.dev/i/acme/new-api" {
				t.Fatalf("ref = %q, want ifc7.dev/i/acme/new-api", report.Interfaces[0].Ref)
			}
			if report.SkippedCount() != 0 {
				t.Fatalf("SkippedCount = %d, want 0", report.SkippedCount())
			}
		})
	}
}
