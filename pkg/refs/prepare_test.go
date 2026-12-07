package refs_test

import (
	"errors"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/ifc7/ifc/pkg/refs"
)

const ownedSchemas = `{"$schema":"https://json-schema.org/draft/2020-12/schema","$defs":{"Address":{"type":"object"},"Carrier":{"type":"string"}}}`

func projectFS() fstest.MapFS {
	return fstest.MapFS{
		"api/schemas.json": {Data: []byte(ownedSchemas)},
		"api/ship.yaml":    {Data: []byte(shipDoc)},
		"api/common/errors.yaml": {Data: []byte(`openapi: 3.1.0
info: {title: errors, version: '1'}
components:
  schemas:
    Error:
      type: object
      properties:
        detail: {$ref: '#/components/schemas/Detail'}
    Detail:
      type: string
`)},
		"api/evil.yaml": {Data: []byte("openapi: 3.1.0\ncomponents:\n  schemas:\n    X: {$ref: schemas.json#/$defs/Address}\n")},
	}
}

const shipDoc = `# shipping
openapi: 3.1.0
info: {title: Shipping, version: "1"}
paths: {}
components:
  schemas:
    Parcel:
      type: object
      properties:
        to: {$ref: schemas.json#/$defs/Address}   # the address
        by: {$ref: "schemas.json#/$defs/Carrier"}
        err: {$ref: common/errors.yaml#/components/schemas/Error}
        hub: {$ref: 'https://dev.ifc7.dev/i/o/other#/$defs/Z'}
`

func prepOpts(path string) refs.PrepareOptions {
	return refs.PrepareOptions{
		Root: projectFS(), SpecPath: path,
		Owned: map[string]string{"api/schemas.json": "schemas", "api/ship.yaml": "shipping-api"},
		Hosts: hosts,
	}
}

func TestPrepare(t *testing.T) {
	t.Parallel()

	t.Run("bundles other files and records owned links", func(t *testing.T) {
		t.Parallel()
		p, err := refs.Prepare([]byte(shipDoc), oas, prepOpts("api/ship.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Links) != 2 || p.Links[0].Interface != "schemas" || p.Links[0].Fragment != "/$defs/Address" || p.Links[1].Fragment != "/$defs/Carrier" {
			t.Errorf("links = %+v", p.Links)
		}
		if len(p.Hub) != 1 || p.Hub[0].Hub.Interface != "other" {
			t.Errorf("hub = %+v", p.Hub)
		}
		out := string(p.Doc)
		for _, want := range []string{"schemas.json#/$defs/Address", "#/components/schemas/Error", "Detail:", "#/components/schemas/Detail"} {
			if !strings.Contains(out, want) {
				t.Errorf("doc lacks %q:\n%s", want, out)
			}
		}
		if strings.Contains(out, "common/errors.yaml") {
			t.Errorf("file ref left in doc:\n%s", out)
		}
	})

	t.Run("a document with nothing to bundle keeps its bytes", func(t *testing.T) {
		t.Parallel()
		doc := "openapi: 3.1.0\ninfo: {title: x, version: '1'}\npaths: {}\ncomponents:\n  schemas:\n    A: {$ref: schemas.json#/$defs/Address}\n"
		p, err := refs.Prepare([]byte(doc), oas, prepOpts("api/ship.yaml"))
		if err != nil || string(p.Doc) != doc || len(p.Links) != 1 {
			t.Errorf("%v %q %+v", err, p.Doc, p.Links)
		}
	})

	for _, c := range []struct {
		name, doc, path, want string
	}{
		{"external URL", "components:\n  schemas:\n    A: {$ref: 'https://example.com/m.json'}\n", "api/ship.yaml", "external"},
		{"leaves the project", "components:\n  schemas:\n    A: {$ref: ../../etc/x.json}\n", "api/ship.yaml", "leaves the project"},
		{"absolute path", "components:\n  schemas:\n    A: {$ref: /etc/x.json}\n", "api/ship.yaml", "leaves the project"},
		{"missing file", "components:\n  schemas:\n    A: {$ref: nope.json#/x}\n", "api/ship.yaml", "nope.json"},
		{"missing fragment in owned file", "components:\n  schemas:\n    A: {$ref: schemas.json#/$defs/Nope}\n", "api/ship.yaml", "/$defs/Nope"},
		{"missing fragment in bundled file", "components:\n  schemas:\n    A: {$ref: common/errors.yaml#/components/schemas/Nope}\n", "api/ship.yaml", "/components/schemas/Nope"},
		{"missing local target", "components:\n  schemas:\n    A: {$ref: '#/components/schemas/Nope'}\n", "api/ship.yaml", "/components/schemas/Nope"},
		{"owned link inside a bundled file", "openapi: 3.1.0\ncomponents:\n  schemas:\n    A: {$ref: evil.yaml#/components/schemas/X}\n", "api/ship.yaml", "owned interface"},
		{"dialect mismatch", "openapi: 3.0.3\ncomponents:\n  schemas:\n    A: {$ref: schemas.json#/$defs/Address}\n", "api/ship.yaml", "OpenAPI 3.0"},
	} {
		t.Run("rejects "+c.name, func(t *testing.T) {
			t.Parallel()
			_, err := refs.Prepare([]byte(c.doc), oas, prepOpts(c.path))
			var ue *refs.UnresolvedError
			if !errors.As(err, &ue) || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v", err)
			}
		})
	}

	t.Run("lists every problem at once", func(t *testing.T) {
		t.Parallel()
		doc := "components:\n  schemas:\n    A: {$ref: 'https://example.com/m.json'}\n    B: {$ref: nope.json}\n    C: {$ref: '#/nope'}\n"
		_, err := refs.Prepare([]byte(doc), oas, prepOpts("api/ship.yaml"))
		var ue *refs.UnresolvedError
		if !errors.As(err, &ue) || len(ue.Problems) != 3 {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("a JSON Schema may link to an owned schema file", func(t *testing.T) {
		t.Parallel()
		doc := `{"$defs":{"A":{"$ref":"schemas.json#/$defs/Address"}}}`
		o := prepOpts("api/other.json")
		o.Owned["api/other.json"] = "other"
		p, err := refs.Prepare([]byte(doc), js, o)
		if err != nil || len(p.Links) != 1 {
			t.Errorf("%v %+v", err, p.Links)
		}
	})
}

func TestLink(t *testing.T) {
	t.Parallel()
	urls := map[string]string{"schemas": "https://dev.ifc7.dev/i/quickship-inc/schemas"}

	t.Run("fills each link and keeps everything else as written", func(t *testing.T) {
		t.Parallel()
		p, err := refs.Prepare([]byte(shipDoc), oas, prepOpts("api/ship.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		out, err := refs.Link(p, urls)
		if err != nil {
			t.Fatal(err)
		}
		got := string(out)
		u := "https://dev.ifc7.dev/i/quickship-inc/schemas"
		want := strings.NewReplacer(
			"schemas.json#/$defs/Address", u+"#/$defs/Address",
			`"schemas.json#/$defs/Carrier"`, `"`+u+`#/$defs/Carrier"`,
		).Replace(string(p.Doc))
		if got != want {
			t.Errorf("got:\n%s\nwant:\n%s", got, want)
		}
		if strings.Contains(got, "schemas.json") {
			t.Errorf("file ref left:\n%s", got)
		}
		// Once filled, nothing is left for the hub to reject.
		if err := refs.Check([]byte(got), refs.ScanOptions{Hosts: hosts}); err != nil {
			t.Errorf("Check: %v", err)
		}
	})

	t.Run("an unbundled document is patched in place", func(t *testing.T) {
		t.Parallel()
		doc := "# keep me\nopenapi: 3.1.0\ncomponents:\n  schemas:\n    A: {$ref: schemas.json#/$defs/Address}   # trailing\n"
		p, err := refs.Prepare([]byte(doc), oas, prepOpts("api/ship.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		out, err := refs.Link(p, urls)
		want := strings.Replace(doc, "schemas.json", urls["schemas"], 1)
		if err != nil || string(out) != want {
			t.Errorf("%v\n%s", err, out)
		}
	})

	t.Run("JSON and single-quoted values", func(t *testing.T) {
		t.Parallel()
		for name, doc := range map[string]string{
			"json":   `{"$defs":{"A":{"$ref":"schemas.json#/$defs/Address"}}}`,
			"single": "$defs:\n  A:\n    $ref: 'schemas.json#/$defs/Address'\n",
		} {
			o := prepOpts("api/other.json")
			o.Owned["api/other.json"] = "other"
			p, err := refs.Prepare([]byte(doc), js, o)
			if err != nil {
				t.Fatal(name, err)
			}
			out, err := refs.Link(p, urls)
			if err != nil || !strings.Contains(string(out), "https://dev.ifc7.dev/i/quickship-inc/schemas#/$defs/Address") {
				t.Errorf("%s: %v\n%s", name, err, out)
			}
		}
	})

	t.Run("no links returns the document", func(t *testing.T) {
		t.Parallel()
		out, err := refs.Link(refs.Prepared{Doc: []byte("a: 1\n")}, nil)
		if err != nil || string(out) != "a: 1\n" {
			t.Errorf("%v %q", err, out)
		}
	})

	t.Run("an interface without a URL is an error", func(t *testing.T) {
		t.Parallel()
		p, _ := refs.Prepare([]byte(shipDoc), oas, prepOpts("api/ship.yaml"))
		if _, err := refs.Link(p, map[string]string{}); err == nil || !strings.Contains(err.Error(), `"schemas"`) {
			t.Errorf("err = %v", err)
		}
	})
}
