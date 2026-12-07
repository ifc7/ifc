package runner_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/ifc7/ifc/pkg/plugins/contract"
	"github.com/ifc7/ifc/pkg/plugins/runner"
	"github.com/ifc7/ifc/pkg/refs"
	"github.com/ifc7/ifc/pkg/spec"
)

// TestNothingFetchesRemoteReferences guards every path a pushed document takes on the hub: none
// of them may load a $ref over the network.
func TestNothingFetchesRemoteReferences(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{"type":"string"}`))
	}))
	defer srv.Close()
	ref := srv.URL + "/s.json"
	oas := []byte(`{"openapi":"3.1.0","info":{"title":"x","version":"1"},"paths":{"/a":{"get":{"responses":{"200":{"description":"ok","content":{"application/json":{"schema":{"$ref":"` + ref + `"}}}}}}}}}`)
	js := []byte(`{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","properties":{"a":{"$ref":"` + ref + `"}}}`)
	reg := runner.DefaultRegistry()
	doc := func(b []byte) contract.SpecificationDocument {
		return contract.NewSpecificationDocument(b, contract.FileFormatJSON)
	}
	steps := map[string]func(){
		"spec.ValidateOpenAPI":    func() { _ = spec.ValidateOpenAPI(oas) },
		"spec.ValidateJSONSchema": func() { _ = spec.ValidateJSONSchema(js) },
		"lint OpenAPI": func() {
			_, _, _ = reg.Lint(contract.LintInput{InterfaceType: contract.InterfaceTypeOpenAPI, Document: doc(oas)})
		},
		"lint JSON Schema": func() {
			_, _, _ = reg.Lint(contract.LintInput{InterfaceType: contract.InterfaceTypeJSONSchema, Document: doc(js)})
		},
		"compare OpenAPI": func() {
			_, _, _ = reg.Compare(contract.CompareInput{InterfaceType: contract.InterfaceTypeOpenAPI, Before: doc(oas), After: doc(oas)})
		},
		"generate OpenAPI Go": func() {
			_, _, _ = reg.Generate(contract.GenerationInput{
				InterfaceType: contract.InterfaceTypeOpenAPI,
				Document:      doc(oas),
				Target:        contract.GenerationTarget{Language: contract.SdkLanguageGo},
				Package:       contract.GenerationPackage{Name: "example.com/x", Version: "v1.0.0"},
			})
		},
		"refs.Check": func() { _ = refs.Check(oas, refs.ScanOptions{Hosts: []string{"ifc7.dev"}}) },
		"refs.Resolve": func() {
			_, _ = refs.Resolve(context.Background(), oas, contract.InterfaceTypeOpenAPI, noHub{}, refs.ResolveOptions{Hosts: []string{"ifc7.dev"}})
		},
		"compare JSON Schema": func() {
			_, _, _ = reg.Compare(contract.CompareInput{InterfaceType: contract.InterfaceTypeJSONSchema, Before: doc(js), After: doc(js)})
		},
	}
	for name, step := range steps {
		before := hits.Load()
		step()
		if n := hits.Load() - before; n != 0 {
			t.Errorf("%s fetched the remote $ref %d times", name, n)
		}
	}
}

// noHub is a Resolver that knows no interfaces. refs.Resolve may only ever ask it.
type noHub struct{}

func (noHub) Resolve(context.Context, refs.HubURL) (refs.Target, error) {
	return refs.Target{}, errors.New("no hub")
}

func (noHub) ResolveRevision(context.Context, string) (refs.Target, error) {
	return refs.Target{}, errors.New("no hub")
}
