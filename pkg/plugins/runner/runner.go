// Package runner resolves and invokes default lint, compare and generate plugins by interface type.
package runner

import (
	"context"
	"errors"
	"fmt"

	"github.com/ifc7/ifc/internal/pkg/crash"
	"github.com/ifc7/ifc/pkg/plugins/contract"
	jsonschemacompare "github.com/ifc7/ifc/pkg/plugins/jsonschema/compare"
	jsonschemalint "github.com/ifc7/ifc/pkg/plugins/jsonschema/lint"
	openapicompare "github.com/ifc7/ifc/pkg/plugins/openapi/compare"
	openapigenerate "github.com/ifc7/ifc/pkg/plugins/openapi/generate"
	openapilint "github.com/ifc7/ifc/pkg/plugins/openapi/lint"
)

// Action identifies a plugin role.
type Action string

const (
	ActionLint     Action = "lint"
	ActionCompare  Action = "compare"
	ActionGenerate Action = "generate"
)

// Linter runs quality analysis on a single specification.
type Linter interface {
	ID() string
	Lint(input contract.LintInput) (contract.LintOutput, error)
}

// Comparator detects changes between two specifications.
type Comparator interface {
	ID() string
	Compare(input contract.CompareInput) (contract.CompareOutput, error)
}

// Generator produces SDK source files from a single specification.
type Generator interface {
	ID() string
	Generate(input contract.GenerationInput) (contract.GenerationOutput, error)
}

// generatorKey selects a generator by interface type and target language.
type generatorKey struct {
	typ  contract.InterfaceType
	lang contract.SdkLanguage
}

// Registry maps interface types to default plugins.
type Registry struct {
	linters     map[contract.InterfaceType]Linter
	comparators map[contract.InterfaceType]Comparator
	generators  map[generatorKey]Generator
}

// DefaultRegistry returns the built-in default plugins for each type/action.
func DefaultRegistry() *Registry {
	return &Registry{
		linters: map[contract.InterfaceType]Linter{
			contract.InterfaceTypeOpenAPI:    openapilint.Plugin{},
			contract.InterfaceTypeJSONSchema: jsonschemalint.Plugin{},
		},
		comparators: map[contract.InterfaceType]Comparator{
			contract.InterfaceTypeOpenAPI:    openapicompare.Plugin{},
			contract.InterfaceTypeJSONSchema: jsonschemacompare.Plugin{},
		},
		generators: map[generatorKey]Generator{
			{contract.InterfaceTypeOpenAPI, contract.SdkLanguageGo}: openapigenerate.Plugin{},
		},
	}
}

// Lint invokes the default linter for the input's interface type.
func (r *Registry) Lint(input contract.LintInput) (contract.LintOutput, string, error) {
	linter, ok := r.linters[input.InterfaceType]
	if !ok {
		return contract.LintOutput{}, "", fmt.Errorf("no lint plugin for interface type %q", input.InterfaceType)
	}
	out, err := linter.Lint(input)
	if err != nil {
		return contract.LintOutput{}, linter.ID(), err
	}
	if out.Score < 0 || out.Score > 100 {
		return contract.LintOutput{}, linter.ID(), fmt.Errorf("lint plugin %s returned invalid score %d", linter.ID(), out.Score)
	}
	return out, linter.ID(), nil
}

// Compare invokes the default comparator for the input's interface type.
func (r *Registry) Compare(input contract.CompareInput) (contract.CompareOutput, string, error) {
	cmp, ok := r.comparators[input.InterfaceType]
	if !ok {
		return contract.CompareOutput{}, "", fmt.Errorf("no compare plugin for interface type %q", input.InterfaceType)
	}
	out, err := cmp.Compare(input)
	if err != nil {
		return contract.CompareOutput{}, cmp.ID(), err
	}
	return out, cmp.ID(), nil
}

// ErrNoGenerator is returned (wrapped) when no generate plugin handles an interface type and
// language, for example JSON Schema.
var ErrNoGenerator = errors.New("no generate plugin")

// HasGenerator reports whether a default generator exists for typ and lang.
func (r *Registry) HasGenerator(typ contract.InterfaceType, lang contract.SdkLanguage) bool {
	_, ok := r.generators[generatorKey{typ, lang}]
	return ok
}

// Generate invokes the default generator for the input's interface type and target language.
func (r *Registry) Generate(input contract.GenerationInput) (contract.GenerationOutput, string, error) {
	gen, ok := r.generators[generatorKey{input.InterfaceType, input.Target.Language}]
	if !ok {
		return contract.GenerationOutput{}, "", fmt.Errorf("%w for interface type %q and language %q", ErrNoGenerator, input.InterfaceType, input.Target.Language)
	}
	out, err := gen.Generate(input)
	if err != nil {
		return out, gen.ID(), err
	}
	return out, gen.ID(), nil
}

// ErrBudgetExceeded is returned (wrapped) when a plugin does not finish
// within the caller's context deadline.
var ErrBudgetExceeded = errors.New("analysis time budget exceeded")

// LintContext is Lint with an overall time budget: it returns
// ErrBudgetExceeded as soon as ctx is done. The plugin itself cannot be
// interrupted; it keeps running in the background until it finishes, bounded
// by the engine's per-rule timeouts, and its result is discarded.
func (r *Registry) LintContext(ctx context.Context, input contract.LintInput) (contract.LintOutput, string, error) {
	type result struct {
		out contract.LintOutput
		id  string
		err error
	}
	id := ""
	if l, ok := r.linters[input.InterfaceType]; ok {
		id = l.ID()
	}
	if err := ctx.Err(); err != nil {
		return contract.LintOutput{}, id, budgetErr(err)
	}
	done := make(chan result, 1)
	go func() {
		// A plugin panic must not crash the CLI: report it as this call's error.
		defer func() {
			if v := recover(); v != nil {
				done <- result{id: id, err: crash.New(v)}
			}
		}()
		out, id, err := r.Lint(input)
		done <- result{out, id, err}
	}()
	select {
	case res := <-done:
		return res.out, res.id, res.err
	case <-ctx.Done():
		return contract.LintOutput{}, id, budgetErr(ctx.Err())
	}
}

// CompareContext is Compare with an overall time budget, like LintContext.
func (r *Registry) CompareContext(ctx context.Context, input contract.CompareInput) (contract.CompareOutput, string, error) {
	type result struct {
		out contract.CompareOutput
		id  string
		err error
	}
	id := ""
	if c, ok := r.comparators[input.InterfaceType]; ok {
		id = c.ID()
	}
	if err := ctx.Err(); err != nil {
		return contract.CompareOutput{}, id, budgetErr(err)
	}
	done := make(chan result, 1)
	go func() {
		// A plugin panic must not crash the CLI: report it as this call's error.
		defer func() {
			if v := recover(); v != nil {
				done <- result{id: id, err: crash.New(v)}
			}
		}()
		out, id, err := r.Compare(input)
		done <- result{out, id, err}
	}()
	select {
	case res := <-done:
		return res.out, res.id, res.err
	case <-ctx.Done():
		return contract.CompareOutput{}, id, budgetErr(ctx.Err())
	}
}

func budgetErr(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%w: %w", ErrBudgetExceeded, err)
	}
	return err
}

// GenerateContext is Generate with an overall time budget, like LintContext.
func (r *Registry) GenerateContext(ctx context.Context, input contract.GenerationInput) (contract.GenerationOutput, string, error) {
	type result struct {
		out contract.GenerationOutput
		id  string
		err error
	}
	id := ""
	if g, ok := r.generators[generatorKey{input.InterfaceType, input.Target.Language}]; ok {
		id = g.ID()
	}
	if err := ctx.Err(); err != nil {
		return contract.GenerationOutput{}, id, budgetErr(err)
	}
	done := make(chan result, 1)
	go func() {
		// A plugin panic must not crash the CLI: report it as this call's error.
		defer func() {
			if v := recover(); v != nil {
				done <- result{id: id, err: crash.New(v)}
			}
		}()
		out, id, err := r.Generate(input)
		done <- result{out, id, err}
	}()
	select {
	case res := <-done:
		return res.out, res.id, res.err
	case <-ctx.Done():
		return contract.GenerationOutput{}, id, budgetErr(ctx.Err())
	}
}
