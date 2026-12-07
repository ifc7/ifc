package refs

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

var testOpts = ScanOptions{Hosts: []string{"dev.ifc7.dev"}}

func TestScan(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		doc  string
		want []Ref
	}{
		{
			name: "one of each kind, yaml",
			doc: `a:
  $ref: '#/b'
b:
  $ref: schemas.json#/$defs/X
c:
  $ref: https://dev.ifc7.dev/i/o/s#/$defs/Y
d:
  $ref: https://example.com/m.json
`,
			want: []Ref{
				{Pointer: "/a/$ref", Line: 2, Value: "#/b", Kind: KindLocal},
				{Pointer: "/b/$ref", Line: 4, Value: "schemas.json#/$defs/X", Kind: KindFile},
				{Pointer: "/c/$ref", Line: 6, Value: "https://dev.ifc7.dev/i/o/s#/$defs/Y", Kind: KindHub,
					Hub: &HubURL{Host: "dev.ifc7.dev", Owner: "o", Interface: "s", Fragment: "/$defs/Y"}},
				{Pointer: "/d/$ref", Line: 8, Value: "https://example.com/m.json", Kind: KindExternal},
			},
		},
		{
			name: "json with arrays and escaped keys",
			doc:  `{"paths":{"/a/b":{"get":[{"$ref":"x.yaml"}]}}}`,
			want: []Ref{{Pointer: "/paths/~1a~1b/get/0/$ref", Line: 1, Value: "x.yaml", Kind: KindFile}},
		},
		{
			name: "property named $ref is not a reference",
			doc:  "properties:\n  $ref:\n    type: string\n",
		},
		{
			name: "hub url for another hub is external",
			doc:  "a:\n  $ref: https://ifc7.dev/i/o/s\n",
			want: []Ref{{Pointer: "/a/$ref", Line: 2, Value: "https://ifc7.dev/i/o/s", Kind: KindExternal}},
		},
		{
			name: "authoring error without scheme is a file",
			doc:  "a:\n  $ref: ifc7.dev/i/quickship-inc/schemas#/$defs/Carrier\n",
			want: []Ref{{Pointer: "/a/$ref", Line: 2, Value: "ifc7.dev/i/quickship-inc/schemas#/$defs/Carrier", Kind: KindFile}},
		},
		{
			name: "relative ref resolves against $id into a hub ref",
			doc:  "$id: https://dev.ifc7.dev/i/o/a\na:\n  $ref: s/v1.0.0#/x\n",
			want: nil, // ../s/v1.0.0 -> /i/o/s/v1.0.0 is checked below
		},
		{
			name: "absolute ref to own $id is local",
			doc:  "$id: https://dev.ifc7.dev/i/o/a\na:\n  $ref: https://dev.ifc7.dev/i/o/a#/b\nb: {}\n",
			want: []Ref{{Pointer: "/a/$ref", Line: 3, Value: "https://dev.ifc7.dev/i/o/a#/b", Kind: KindLocal}},
		},
		{
			name: "fragment-only is local even with $id",
			doc:  "$id: https://example.com/x\na:\n  $ref: '#/b'\n",
			want: []Ref{{Pointer: "/a/$ref", Line: 3, Value: "#/b", Kind: KindLocal}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := Scan([]byte(tt.doc), testOpts)
			if err != nil {
				t.Fatal(err)
			}
			if tt.name == "relative ref resolves against $id into a hub ref" {
				if len(got) != 1 {
					t.Fatalf("got %d refs", len(got))
				}
				eq(t, KindHub, got[0].Kind)
				eq(t, "v1.0.0", got[0].Hub.Version)
				eq(t, "s", got[0].Hub.Interface)
				return
			}
			eq(t, tt.want, got)
		})
	}

	t.Run("invalid document", func(t *testing.T) {
		t.Parallel()
		_, err := Scan([]byte("a: [unclosed"), testOpts)
		if err == nil {
			t.Error("want error")
		}
	})
}

func TestCheck(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		doc     string
		reasons []string // substring per expected problem, in order
	}{
		{name: "clean", doc: "a:\n  $ref: '#/b'\nb:\n  c: 1\n"},
		{name: "whole-document ref", doc: "a:\n  $ref: '#'\n"},
		{name: "anchor is not checked", doc: "a:\n  $ref: '#foo'\n"},
		{name: "hub url accepted", doc: "a:\n  $ref: https://dev.ifc7.dev/i/o/s#/x\n"},
		{name: "escaped pointer", doc: "a:\n  $ref: '#/p~1q/r%20s'\np/q:\n  'r s': 1\n"},
		{name: "array index", doc: "a:\n  $ref: '#/l/1'\nl: [x, y]\n"},
		{name: "yaml alias is followed", doc: "a:\n  $ref: '#/b/c'\nx: &x {c: 1}\nb: *x\n"},
		{
			name:    "file",
			doc:     "a:\n  $ref: schemas.json#/$defs/X\n",
			reasons: []string{"file"},
		},
		{
			name:    "external",
			doc:     "a:\n  $ref: https://example.com/m.json\n",
			reasons: []string{"external"},
		},
		{
			name:    "missing local fragment",
			doc:     "a:\n  $ref: '#/components/schemas/Nope'\ncomponents: {}\n",
			reasons: []string{"/components/schemas/Nope"},
		},
		{
			name:    "bad array index",
			doc:     "a:\n  $ref: '#/l/5'\nl: [x]\n",
			reasons: []string{"/l/5"},
		},
		{
			name:    "problems are listed in document order",
			doc:     "a:\n  $ref: '#/nope'\nb:\n  $ref: x.json\nc:\n  $ref: https://example.com/y\n",
			reasons: []string{"/nope", "file", "external"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := Check([]byte(tt.doc), testOpts)
			if len(tt.reasons) == 0 {
				if err != nil {
					t.Error(err)
				}
				return
			}
			var ue *UnresolvedError
			if !errors.As(err, &ue) || !errors.Is(err, ErrUnresolved) {
				t.Fatalf("want UnresolvedError, got %v", err)
			}
			if len(ue.Problems) != len(tt.reasons) {
				t.Fatalf("got %d problems: %v", len(ue.Problems), err)
			}
			for i, want := range tt.reasons {
				if !strings.Contains(ue.Problems[i].Reason, want) {
					t.Errorf("problem %d: %q lacks %q", i, ue.Problems[i].Reason, want)
				}
				if ue.Problems[i].Line == 0 {
					t.Errorf("problem %d has no line", i)
				}
			}
		})
	}

	t.Run("sibling file refs: every one is listed", func(t *testing.T) {
		t.Parallel()
		var b strings.Builder
		b.WriteString("openapi: 3.1.0\ncomponents:\n  schemas:\n")
		for i := range 18 {
			fmt.Fprintf(&b, "    S%d:\n      $ref: schemas.json#/$defs/D%d\n", i, i)
		}
		err := Check([]byte(b.String()), testOpts)
		var ue *UnresolvedError
		if !errors.As(err, &ue) {
			t.Fatal(err)
		}
		eq(t, 18, len(ue.Problems))
		if !strings.Contains(err.Error(), "18 unresolved references") {
			t.Error(err)
		}
		if !strings.Contains(err.Error(), "schemas.json#/$defs/D17") {
			t.Error(err)
		}
	})

	t.Run("invalid document", func(t *testing.T) {
		t.Parallel()
		if Check([]byte("a: [unclosed"), testOpts) == nil {
			t.Error("want error")
		}
	})
}
