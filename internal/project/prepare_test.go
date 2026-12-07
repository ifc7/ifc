package project

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ifc7/ifc/internal/client"
	"github.com/ifc7/ifc/internal/tui"
	"github.com/ifc7/ifc/pkg/refs"
)

const (
	schemasDoc  = "openapi: 3.0.3\ninfo:\n  title: c\n  version: 1.0.0\npaths: {}\ncomponents:\n  schemas:\n    Parcel:\n      type: object\n"
	shippingDoc = "openapi: 3.0.3\ninfo:\n  title: s\n  version: 1.0.0\npaths: {}\ncomponents:\n  schemas:\n    Parcel:\n      $ref: 'schemas.yaml#/components/schemas/Parcel'\n"
)

func writeFiles(t *testing.T, files map[string]string) {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("IFC_HUB_URL", "https://dev.ifc7.dev")
	for name, body := range files {
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func prepareProject(t *testing.T, cfg Config) *Project {
	t.Helper()
	p, err := projectWithMockClient(t, cfg, Manifest{Interfaces: map[string]*ManifestInterface{}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestProject_prepareSpec(t *testing.T) {
	t.Run("keeps an owned link as written until the target is on the hub", func(t *testing.T) {
		writeFiles(t, map[string]string{"schemas.yaml": schemasDoc, "shipping.yaml": shippingDoc})
		p := prepareProject(t, Config{Own: []Owned{
			{Name: "schemas", Path: "schemas.yaml"},
			{Name: "shipping", Path: "shipping.yaml"},
		}})
		got, err := p.prepareSpec(p.config.Own[1], []byte(shippingDoc))
		if err != nil {
			t.Fatal(err)
		}
		if got.Filled || len(got.Links) != 1 || got.Links[0].Interface != "schemas" {
			t.Fatalf("filled=%v links=%+v", got.Filled, got.Links)
		}
	})
	t.Run("fills an owned link with the hub URL once the target has a ref", func(t *testing.T) {
		writeFiles(t, map[string]string{"schemas.yaml": schemasDoc, "shipping.yaml": shippingDoc})
		p := prepareProject(t, Config{Own: []Owned{
			{Name: "schemas", Ref: "/i/acme/schemas", Path: "schemas.yaml"},
			{Name: "shipping", Path: "shipping.yaml"},
		}})
		got, err := p.prepareSpec(p.config.Own[1], []byte(shippingDoc))
		if err != nil {
			t.Fatal(err)
		}
		if !got.Filled || !strings.Contains(string(got.Doc), "https://dev.ifc7.dev/i/acme/schemas#/components/schemas/Parcel") {
			t.Fatalf("filled=%v doc=%s", got.Filled, got.Doc)
		}
	})
	t.Run("bundles a file that is not owned", func(t *testing.T) {
		writeFiles(t, map[string]string{"shared.yaml": schemasDoc, "shipping.yaml": strings.Replace(shippingDoc, "schemas.yaml", "shared.yaml", 1)})
		p := prepareProject(t, Config{Own: []Owned{{Name: "shipping", Path: "shipping.yaml"}}})
		got, err := p.prepareSpec(p.config.Own[0], []byte(strings.Replace(shippingDoc, "schemas.yaml", "shared.yaml", 1)))
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Links) != 0 || strings.Contains(string(got.Doc), "shared.yaml") || !strings.Contains(string(got.Doc), "Parcel") {
			t.Fatalf("links=%+v doc=%s", got.Links, got.Doc)
		}
	})
	t.Run("rejects a path that escapes the project", func(t *testing.T) {
		doc := strings.Replace(shippingDoc, "schemas.yaml", "../outside.yaml", 1)
		writeFiles(t, map[string]string{"shipping.yaml": doc})
		p := prepareProject(t, Config{Own: []Owned{{Name: "shipping", Path: "shipping.yaml"}}})
		_, err := p.prepareSpec(p.config.Own[0], []byte(doc))
		var pe *PrepareError
		if !errors.As(err, &pe) || !errors.Is(err, refs.ErrUnresolved) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("rejects an external URL naming the file and line", func(t *testing.T) {
		doc := strings.Replace(shippingDoc, "schemas.yaml#/components/schemas/Parcel", "https://example.com/p.json#/Parcel", 1)
		writeFiles(t, map[string]string{"shipping.yaml": doc})
		p := prepareProject(t, Config{Own: []Owned{{Name: "shipping", Path: "shipping.yaml"}}})
		_, err := p.prepareSpec(p.config.Own[0], []byte(doc))
		if err == nil || !strings.Contains(err.Error(), "shipping.yaml:9") || !strings.Contains(err.Error(), "https://example.com/p.json") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestProject_orderByLinks(t *testing.T) {
	own := func(names ...string) []Owned {
		var out []Owned
		for _, n := range names {
			out = append(out, Owned{Name: n, Path: n + ".yaml"})
		}
		return out
	}
	manifest := func(links map[string]string) Manifest {
		m := Manifest{Interfaces: map[string]*ManifestInterface{}}
		for from, to := range links {
			m.Interfaces[from] = &ManifestInterface{Links: []refs.OwnedLink{{Pointer: "/x", Interface: to}}}
		}
		return m
	}
	names := func(os []Owned) string {
		var s []string
		for _, o := range os {
			s = append(s, o.Name)
		}
		return strings.Join(s, ",")
	}
	t.Run("puts linked interfaces first and keeps the rest in order", func(t *testing.T) {
		p := prepareProject(t, Config{})
		p.manifest = manifest(map[string]string{"a": "c"})
		got, err := p.orderByLinks(own("a", "b", "c"))
		if err != nil || names(got) != "c,a,b" {
			t.Fatalf("got %s, %v", names(got), err)
		}
	})
	t.Run("reports a cycle", func(t *testing.T) {
		p := prepareProject(t, Config{})
		p.manifest = manifest(map[string]string{"a": "b", "b": "a"})
		_, err := p.orderByLinks(own("a", "b"))
		if err == nil || !strings.Contains(err.Error(), "a -> b -> a") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestProject_Commit_ownedLinks(t *testing.T) {
	writeFiles(t, map[string]string{"schemas.yaml": schemasDoc, "shipping.yaml": shippingDoc})
	orig := promptNewInterfaceCommit
	promptNewInterfaceCommit = func(_ context.Context, name string, typ client.InterfaceType) (tui.NewInterface, error) {
		return tui.NewInterface{Name: name, Type: typ}, nil
	}
	t.Cleanup(func() { promptNewInterfaceCommit = orig })

	p, err := projectWithMockClient(t, Config{Own: []Owned{
		{Name: "schemas", Path: "schemas.yaml"},
		{Name: "shipping", Path: "shipping.yaml"},
	}}, Manifest{Interfaces: map[string]*ManifestInterface{}}, expectCurrentUserID)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Commit(context.Background(), CommitParams{}); err != nil {
		t.Fatal(err)
	}
	ifc := p.manifest.Interfaces["shipping"]
	if ifc == nil || !ifc.LinksPending || len(ifc.Links) != 1 {
		t.Fatalf("manifest entry = %+v", ifc)
	}
	// Only the dependency itself changing leaves the dependent's committed bytes alone.
	if _, _, ok := p.manifest.findInterface("schemas"); !ok {
		t.Fatal("schemas not committed")
	}
}
