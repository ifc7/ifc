package refs

import (
	"testing"
)

func TestParseHubURL(t *testing.T) {
	t.Parallel()
	hosts := []string{"ifc7.dev", "dev.ifc7.dev", "localhost:8080"}
	tests := []struct {
		name string
		in   string
		want HubURL
		ok   bool
	}{
		{"unversioned", "https://dev.ifc7.dev/i/quickship-inc/schemas", HubURL{Host: "dev.ifc7.dev", Owner: "quickship-inc", Interface: "schemas"}, true},
		{"fragment", "https://dev.ifc7.dev/i/quickship-inc/schemas#/$defs/Address", HubURL{Host: "dev.ifc7.dev", Owner: "quickship-inc", Interface: "schemas", Fragment: "/$defs/Address"}, true},
		{"versioned", "https://ifc7.dev/i/acme/api/v1.3.0#/components/schemas/X", HubURL{Host: "ifc7.dev", Owner: "acme", Interface: "api", Version: "v1.3.0", Fragment: "/components/schemas/X"}, true},
		{"personal owner", "https://ifc7.dev/i/@alice/api", HubURL{Host: "ifc7.dev", Owner: "@alice", Interface: "api"}, true},
		{"host case", "https://IFC7.dev/i/a/b", HubURL{Host: "ifc7.dev", Owner: "a", Interface: "b"}, true},
		{"localhost http", "http://localhost:8080/i/a/b", HubURL{Host: "localhost:8080", Owner: "a", Interface: "b"}, true},
		{"http on real host", "http://ifc7.dev/i/a/b", HubURL{}, false},
		{"other hub", "https://example.com/i/a/b", HubURL{}, false},
		{"not an interface path", "https://ifc7.dev/x/a/b", HubURL{}, false},
		{"missing interface", "https://ifc7.dev/i/a", HubURL{}, false},
		{"too many segments", "https://ifc7.dev/i/a/b/v1.0.0/extra", HubURL{}, false},
		{"bad version", "https://ifc7.dev/i/a/b/1.0.0", HubURL{}, false},
		{"partial version", "https://ifc7.dev/i/a/b/v1.0", HubURL{}, false},
		{"query", "https://ifc7.dev/i/a/b?x=1", HubURL{}, false},
		{"anchor fragment", "https://ifc7.dev/i/a/b#Foo", HubURL{}, false},
		{"relative", "schemas.json#/$defs/X", HubURL{}, false},
		{"empty", "", HubURL{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, ok := ParseHubURL(tt.in, hosts)
			eq(t, tt.ok, ok)
			eq(t, tt.want, got)
		})
	}
}

func TestHubURL(t *testing.T) {
	t.Parallel()
	u := HubURL{Host: "ifc7.dev", Owner: "a", Interface: "b", Fragment: "/x"}
	eq(t, "https://ifc7.dev/i/a/b", u.URL())
	eq(t, "https://ifc7.dev/i/a/b#/x", u.String())
	if !(u.Floating()) {
		t.Error("want true")
	}
	u.Version = "v1.0.0"
	if u.Floating() {
		t.Error("want false")
	}
	eq(t, "https://ifc7.dev/i/a/b/v1.0.0", u.URL())
}
