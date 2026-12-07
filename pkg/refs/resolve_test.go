package refs_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/ifc7/ifc/pkg/plugins/contract"
	"github.com/ifc7/ifc/pkg/plugins/runner"
	"github.com/ifc7/ifc/pkg/refs"
)

const (
	oas = contract.InterfaceTypeOpenAPI
	js  = contract.InterfaceTypeJSONSchema
)

var hosts = []string{"dev.ifc7.dev"}

const (
	schemasURL = "https://dev.ifc7.dev/i/quickship-inc/schemas"
	oasURL     = "https://dev.ifc7.dev/i/quickship-inc/oasdoc"
)

// stub is an in-memory hub.
type stub struct {
	byURL    map[string]refs.Target
	byRev    map[string]refs.Target
	forbid   map[string]bool
	resolves int
}

func newStub(ts map[string]refs.Target) *stub {
	s := &stub{byURL: ts, byRev: map[string]refs.Target{}, forbid: map[string]bool{}}
	for _, t := range ts {
		s.byRev[t.RevisionID] = t
	}
	return s
}

func (s *stub) Resolve(_ context.Context, u refs.HubURL) (refs.Target, error) {
	s.resolves++
	if s.forbid[u.URL()] {
		return refs.Target{}, refs.ErrForbidden
	}
	t, ok := s.byURL[u.URL()]
	if !ok {
		return refs.Target{}, refs.ErrNotFound
	}
	return t, nil
}

func (s *stub) ResolveRevision(_ context.Context, id string) (refs.Target, error) {
	t, ok := s.byRev[id]
	if !ok {
		return refs.Target{}, refs.ErrNotFound
	}
	return t, nil
}

const schemasDoc = `$schema: https://json-schema.org/draft/2020-12/schema
$defs:
  Address:
    type: object
    properties:
      street: {type: string}
      country: {$ref: '#/$defs/Country'}
  Country:
    type: string
  Node:
    type: object
    properties:
      next: {$ref: '#/$defs/Node'}
`

func schemasTarget() refs.Target {
	return refs.Target{InterfaceID: "interface_s", RevisionID: "revision_s1", Type: js, Spec: []byte(schemasDoc)}
}

const shippingDoc = `openapi: 3.1.0
info: {title: Shipping, version: "1"}
paths:
  /a:
    get:
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema:
                $ref: https://dev.ifc7.dev/i/quickship-inc/schemas#/$defs/Address
components:
  schemas:
    Parcel:
      type: object
      properties:
        to: {$ref: https://dev.ifc7.dev/i/quickship-inc/schemas#/$defs/Address}
        c: {$ref: https://dev.ifc7.dev/i/quickship-inc/schemas#/$defs/Country}
        n: {$ref: https://dev.ifc7.dev/i/quickship-inc/schemas#/$defs/Node}
`

func problems(t *testing.T, err error) []refs.Problem {
	t.Helper()
	var ue *refs.UnresolvedError
	if !errors.As(err, &ue) {
		t.Fatalf("want UnresolvedError, got %v", err)
	}
	return ue.Problems
}

func TestResolve(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	opts := refs.ResolveOptions{Hosts: hosts}

	t.Run("shipping-api: one lock entry and a self-contained copy", func(t *testing.T) {
		t.Parallel()
		s := newStub(map[string]refs.Target{schemasURL: schemasTarget()})
		res, err := refs.Resolve(ctx, []byte(shippingDoc), oas, s, opts)
		if err != nil {
			t.Fatal(err)
		}
		if s.resolves != 1 {
			t.Errorf("resolved %d times, want 1", s.resolves)
		}
		if len(res.Lock.Entries) != 1 {
			t.Fatalf("lock = %+v", res.Lock)
		}
		e := res.Lock.Entries[0]
		if e.URL != schemasURL || e.InterfaceID != "interface_s" || e.RevisionID != "revision_s1" || e.Release != "" || !e.Floating || len(e.SHA256) != 64 {
			t.Errorf("entry = %+v", e)
		}
		out := string(res.Resolved)
		if strings.Contains(out, "ifc7.dev") {
			t.Errorf("hub URL left in resolved copy:\n%s", out)
		}
		for _, want := range []string{"#/components/schemas/Address", "#/components/schemas/Country", "#/components/schemas/Node", "Parcel:"} {
			if !strings.Contains(out, want) {
				t.Errorf("resolved copy lacks %s:\n%s", want, out)
			}
		}
		if err := refs.Check(res.Resolved, refs.ScanOptions{Hosts: hosts}); err != nil {
			t.Errorf("resolved copy fails Check: %v\n%s", err, out)
		}
		if o := res.Origins["/components/schemas/Address"]; o.InterfaceID != "interface_s" || o.Pointer != "/$defs/Address" {
			t.Errorf("origin = %+v", o)
		}
		// The Go generator accepts it.
		reg := runner.DefaultRegistry()
		_, _, err = reg.Generate(contract.GenerationInput{
			InterfaceType: oas,
			Document:      contract.NewSpecificationDocument(res.Resolved, contract.FileFormatYAML),
			Target:        contract.GenerationTarget{Language: contract.SdkLanguageGo},
			Package:       contract.GenerationPackage{Name: "example.com/x", Version: "v1.0.0"},
		})
		if err != nil {
			t.Errorf("generate: %v", err)
		}
	})

	t.Run("released target is recorded with its release and pinned versions are not floating", func(t *testing.T) {
		t.Parallel()
		tg := schemasTarget()
		tg.Release = "v1.0.0"
		s := newStub(map[string]refs.Target{schemasURL: tg, schemasURL + "/v1.0.0": tg})
		doc := strings.ReplaceAll(shippingDoc, "/schemas#", "/schemas/v1.0.0#")
		res, err := refs.Resolve(ctx, []byte(doc), oas, s, opts)
		if err != nil {
			t.Fatal(err)
		}
		e := res.Lock.Entries[0]
		if e.Floating || e.Release != "v1.0.0" || e.URL != schemasURL+"/v1.0.0" {
			t.Errorf("entry = %+v", e)
		}
	})

	t.Run("no hub refs: document unchanged and empty lock", func(t *testing.T) {
		t.Parallel()
		doc := "openapi: 3.1.0\ninfo: {title: x, version: '1'}\npaths: {}\n"
		res, err := refs.Resolve(ctx, []byte(doc), oas, newStub(nil), opts)
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Lock.Entries) != 0 || !strings.Contains(string(res.Resolved), "openapi: 3.1.0") {
			t.Errorf("res = %+v", res)
		}
	})

	t.Run("JSON format is preserved", func(t *testing.T) {
		t.Parallel()
		doc := `{"$defs":{"A":{"$ref":"` + schemasURL + `#/$defs/Address"}}}`
		s := newStub(map[string]refs.Target{schemasURL: schemasTarget()})
		res, err := refs.Resolve(ctx, []byte(doc), js, s, opts)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(string(res.Resolved), "{") || !strings.Contains(string(res.Resolved), `"$ref": "#/$defs/Address2"`) && !strings.Contains(string(res.Resolved), `"$ref": "#/$defs/Address"`) {
			t.Errorf("resolved:\n%s", res.Resolved)
		}
	})

	t.Run("name clash gets a suffix", func(t *testing.T) {
		t.Parallel()
		doc := shippingDoc + "    Address:\n      type: string\n"
		s := newStub(map[string]refs.Target{schemasURL: schemasTarget()})
		res, err := refs.Resolve(ctx, []byte(doc), oas, s, opts)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(res.Resolved), "#/components/schemas/Address2") {
			t.Errorf("resolved:\n%s", res.Resolved)
		}
	})

	t.Run("transitive dependencies follow the target's lock", func(t *testing.T) {
		t.Parallel()
		baseURL := "https://dev.ifc7.dev/i/quickship-inc/base"
		base := refs.Target{InterfaceID: "interface_b", RevisionID: "revision_b1", Type: js, Spec: []byte("$defs:\n  Id: {type: string}\n")}
		mid := refs.Target{
			InterfaceID: "interface_m", RevisionID: "revision_m1", Type: js,
			Spec: []byte("$defs:\n  Thing:\n    properties:\n      id: {$ref: " + baseURL + "#/$defs/Id}\n"),
		}
		mid.Lock.Entries = []refs.LockEntry{{URL: baseURL, InterfaceID: "interface_b", RevisionID: "revision_b1", Floating: true, SHA256: sha(base.Spec)}}
		midURL := "https://dev.ifc7.dev/i/quickship-inc/mid"
		s := newStub(map[string]refs.Target{midURL: mid, baseURL: base})
		doc := "components:\n  schemas:\n    X: {$ref: " + midURL + "#/$defs/Thing}\nopenapi: 3.1.0\n"
		res, err := refs.Resolve(ctx, []byte(doc), oas, s, opts)
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Lock.Entries) != 1 {
			t.Errorf("lock lists only direct dependencies: %+v", res.Lock)
		}
		if out := string(res.Resolved); !strings.Contains(out, "Thing:") || !strings.Contains(out, "Id:") || strings.Contains(out, "ifc7.dev") {
			t.Errorf("resolved:\n%s", out)
		}
		if o := res.Origins["/components/schemas/Id"]; o.InterfaceID != "interface_b" {
			t.Errorf("origin = %+v", o)
		}
	})

	t.Run("problems", func(t *testing.T) {
		t.Parallel()
		cycleURL := "https://dev.ifc7.dev/i/quickship-inc/loop"
		loop := refs.Target{
			InterfaceID: "interface_self", RevisionID: "revision_l1", Type: js,
			Spec: []byte("$defs:\n  L: {type: string}\n"),
		}
		oas30 := "openapi: 3.0.3\ninfo: {title: x, version: '1'}\npaths: {}\ncomponents:\n  schemas:\n    A: {$ref: " + schemasURL + "#/$defs/Address}\n"
		tests := []struct {
			name   string
			doc    string
			setup  func(*stub)
			self   string
			reason string
		}{
			{name: "not found", doc: shippingDoc, reason: "not found"},
			{name: "forbidden", doc: shippingDoc, setup: func(s *stub) { s.forbid[schemasURL] = true }, reason: "not permitted"},
			{name: "missing fragment", doc: strings.ReplaceAll(shippingDoc, "$defs/Country", "$defs/Nope"), reason: "/$defs/Nope"},
			{name: "dialect mismatch", doc: oas30, reason: "OpenAPI 3.0"},
			{name: "dependency cycle", doc: "openapi: 3.1.0\ncomponents:\n  schemas:\n    A: {$ref: " + cycleURL + "#/$defs/L}\n", self: "interface_self", reason: "cycle"},
			{name: "file ref", doc: "openapi: 3.1.0\ncomponents:\n  schemas:\n    A: {$ref: schemas.json#/x}\n", reason: "file"},
			{name: "whole OpenAPI document", doc: "components:\n  schemas:\n    A: {$ref: " + oasURL + "}\nopenapi: 3.1.0\n", reason: "whole OpenAPI"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				s := newStub(map[string]refs.Target{
					schemasURL: schemasTarget(),
					cycleURL:   loop,
					oasURL:     {InterfaceID: "interface_o", RevisionID: "revision_o1", Type: oas, Spec: []byte("openapi: 3.1.0\n")},
				})
				if tt.name == "not found" {
					s = newStub(nil)
				}
				if tt.setup != nil {
					tt.setup(s)
				}
				o := opts
				o.SelfInterfaceID = tt.self
				_, err := refs.Resolve(ctx, []byte(tt.doc), oas, s, o)
				ps := problems(t, err)
				if !strings.Contains(fmt.Sprint(ps), tt.reason) {
					t.Errorf("problems %v lack %q", ps, tt.reason)
				}
			})
		}

		t.Run("all problems at once", func(t *testing.T) {
			t.Parallel()
			doc := "openapi: 3.1.0\ncomponents:\n  schemas:\n    A: {$ref: schemas.json#/x}\n    B: {$ref: '#/nope'}\n    C: {$ref: " + schemasURL + "#/$defs/Address}\n"
			_, err := refs.Resolve(ctx, []byte(doc), oas, newStub(nil), opts)
			if n := len(problems(t, err)); n != 3 {
				t.Errorf("got %d problems: %v", n, err)
			}
		})
	})

	t.Run("resolver failure aborts", func(t *testing.T) {
		t.Parallel()
		_, err := refs.Resolve(ctx, []byte(shippingDoc), oas, failing{}, opts)
		if err == nil || errors.Is(err, refs.ErrUnresolved) {
			t.Errorf("err = %v", err)
		}
	})
}

type failing struct{ *stub }

func (failing) Resolve(context.Context, refs.HubURL) (refs.Target, error) {
	return refs.Target{}, errors.New("database down")
}

func TestResolveLocked(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	opts := refs.ResolveOptions{Hosts: hosts}
	s := newStub(map[string]refs.Target{schemasURL: schemasTarget()})
	res, err := refs.Resolve(ctx, []byte(shippingDoc), oas, s, opts)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("reproduces the same bytes without resolving URLs", func(t *testing.T) {
		t.Parallel()
		s := newStub(map[string]refs.Target{schemasURL: schemasTarget()})
		got, err := refs.ResolveLockedWith(ctx, []byte(shippingDoc), oas, res.Lock, s, opts)
		if err != nil {
			t.Fatal(err)
		}
		if string(got.Resolved) != string(res.Resolved) {
			t.Errorf("bytes differ:\n%s\n---\n%s", got.Resolved, res.Resolved)
		}
		if s.resolves != 0 {
			t.Errorf("resolved %d URLs", s.resolves)
		}
	})

	t.Run("a changed target is a lock mismatch", func(t *testing.T) {
		t.Parallel()
		tg := schemasTarget()
		tg.Spec = append(tg.Spec, "# edited\n"...)
		s := newStub(map[string]refs.Target{schemasURL: tg})
		_, err := refs.ResolveLockedWith(ctx, []byte(shippingDoc), oas, res.Lock, s, opts)
		if !errors.Is(err, refs.ErrLockMismatch) {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("an entry missing from the lock is a lock mismatch", func(t *testing.T) {
		t.Parallel()
		_, err := refs.ResolveLockedWith(ctx, []byte(shippingDoc), oas, refs.Lock{}, s, opts)
		if !errors.Is(err, refs.ErrLockMismatch) {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("a revision that is gone names the dependency", func(t *testing.T) {
		t.Parallel()
		_, err := refs.ResolveLockedWith(ctx, []byte(shippingDoc), oas, res.Lock, newStub(nil), opts)
		if !errors.Is(err, refs.ErrNotFound) || !strings.Contains(err.Error(), schemasURL) {
			t.Errorf("err = %v", err)
		}
	})
}

func sha(b []byte) string { return refs.Checksum(b) }
