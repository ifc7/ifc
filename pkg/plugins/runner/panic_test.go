package runner

import (
	"context"
	"errors"
	"testing"

	"github.com/ifc7/ifc/internal/pkg/crash"
	"github.com/ifc7/ifc/pkg/plugins/contract"
)

type panicPlugin struct{}

func (panicPlugin) ID() string { return "panic@test" }
func (panicPlugin) Lint(contract.LintInput) (contract.LintOutput, error) {
	panic("lint plugin bug")
}
func (panicPlugin) Compare(contract.CompareInput) (contract.CompareOutput, error) {
	panic("compare plugin bug")
}
func (panicPlugin) Generate(contract.GenerationInput) (contract.GenerationOutput, error) {
	panic("generate plugin bug")
}

// A plugin runs in its own goroutine, where a panic would end the process with
// Go's exit status 2, the status ifc uses for incorrect usage. The runner must
// return it as an error instead.
func TestRegistry_PluginPanicIsAnError(t *testing.T) {
	r := &Registry{
		linters:     map[contract.InterfaceType]Linter{contract.InterfaceTypeOpenAPI: panicPlugin{}},
		comparators: map[contract.InterfaceType]Comparator{contract.InterfaceTypeOpenAPI: panicPlugin{}},
		generators:  map[generatorKey]Generator{{contract.InterfaceTypeOpenAPI, contract.SdkLanguageGo}: panicPlugin{}},
	}
	ctx := context.Background()
	calls := map[string]func() (string, error){
		"lint": func() (string, error) {
			_, id, err := r.LintContext(ctx, contract.LintInput{InterfaceType: contract.InterfaceTypeOpenAPI})
			return id, err
		},
		"compare": func() (string, error) {
			_, id, err := r.CompareContext(ctx, contract.CompareInput{InterfaceType: contract.InterfaceTypeOpenAPI})
			return id, err
		},
		"generate": func() (string, error) {
			_, id, err := r.GenerateContext(ctx, contract.GenerationInput{
				InterfaceType: contract.InterfaceTypeOpenAPI,
				Target:        contract.GenerationTarget{Language: contract.SdkLanguageGo},
			})
			return id, err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			id, err := call()
			var pe *crash.PanicError
			if !errors.As(err, &pe) {
				t.Fatalf("err = %v, want a *crash.PanicError", err)
			}
			if id != "panic@test" {
				t.Errorf("id = %q, want the plugin's id", id)
			}
		})
	}
}
