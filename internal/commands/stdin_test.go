package commands

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/ifc7/ifc/internal/pkg/fileio"
)

// pipeStdin makes "-" read s for the rest of the test.
func pipeStdin(t *testing.T, s string) {
	t.Helper()
	orig := fileio.Stdin
	fileio.Stdin = strings.NewReader(s)
	t.Cleanup(func() { fileio.Stdin = orig })
}

// R1: ifc lint - lints what is piped in, and calls it "-".
func TestStdin_LintReadsStdin(t *testing.T) {
	t.Chdir(t.TempDir()) // no ifc.yaml
	pipeStdin(t, testOpenAPI)

	stdout, _, err := runIfc(t, "lint", "-")
	if err != nil {
		t.Fatalf("lint -: %v\n%s", err, stdout)
	}
	if !strings.HasPrefix(stdout, "-\n") {
		t.Fatalf("report is not headed by -:\n%s", stdout)
	}
	if !strings.Contains(stdout, "score:") {
		t.Fatalf("no score in\n%s", stdout)
	}

	pipeStdin(t, testOpenAPI)
	stdout, _, err = runIfc(t, "lint", "-", "--json")
	if err != nil {
		t.Fatalf("lint - --json: %v\n%s", err, stdout)
	}
	var rep struct {
		Interfaces []struct {
			Path string `json:"path"`
		} `json:"interfaces"`
	}
	if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
		t.Fatalf("%v\n%s", err, stdout)
	}
	if len(rep.Interfaces) != 1 || rep.Interfaces[0].Path != "-" {
		t.Fatalf("path = %+v, want one report with path -", rep.Interfaces)
	}
}

// R1: ifc compare accepts - on either side.
func TestStdin_CompareReadsStdin(t *testing.T) {
	t.Chdir(t.TempDir())
	after := writeTemp(t, "after.yaml", testOpenAPI)

	pipeStdin(t, testOpenAPI)
	stdout, _, err := runIfc(t, "compare", "-", after)
	if err != nil {
		t.Fatalf("compare - after: %v\n%s", err, stdout)
	}
	if !strings.Contains(stdout, "before:   -\n") {
		t.Fatalf("before is not -:\n%s", stdout)
	}

	pipeStdin(t, testOpenAPI)
	stdout, _, err = runIfc(t, "compare", after, "-")
	if err != nil {
		t.Fatalf("compare after -: %v\n%s", err, stdout)
	}
	if !strings.Contains(stdout, "after:    -\n") || !strings.Contains(stdout, "breaking:") {
		t.Fatalf("after is not -, or no breaking line:\n%s", stdout)
	}
}

// R1: "-" also works inside a project, where arguments are resolved against
// ifc.yaml first. A file named "-" is still reachable as "./-".
func TestStdin_LintInProject(t *testing.T) {
	freshCheckout(t, ciIfcYAML, map[string]string{"api/v0.yaml": testOpenAPI})
	pipeStdin(t, testOpenAPI)

	stdout, _, err := runIfc(t, "lint", "-")
	if err != nil {
		t.Fatalf("lint - in a project: %v\n%s", err, stdout)
	}
	if !strings.HasPrefix(stdout, "-\n") {
		t.Fatalf("report is not headed by -:\n%s", stdout)
	}

	if err := os.WriteFile("-", []byte(testOpenAPI), 0o600); err != nil {
		t.Fatal(err)
	}
	pipeStdin(t, "not a specification at all")
	stdout, _, err = runIfc(t, "lint", "./-")
	if err != nil {
		t.Fatalf("lint ./- read the pipe instead of the file: %v\n%s", err, stdout)
	}
	if !strings.HasPrefix(stdout, "./-\n") {
		t.Fatalf("report is not headed by ./-:\n%s", stdout)
	}
}

// R1: ifc collection validate - validates what is piped in.
func TestStdin_CollectionValidateReadsStdin(t *testing.T) {
	t.Chdir(t.TempDir())
	pipeStdin(t, testPostman)

	stdout, _, err := runIfc(t, "collection", "validate", "-")
	if err != nil {
		t.Fatalf("collection validate -: %v\n%s", err, stdout)
	}
	if !strings.Contains(stdout, "POSTMAN_2_1") || !strings.Contains(stdout, "0 errors, 0 warnings") {
		t.Fatalf("stdout = %q", stdout)
	}

	pipeStdin(t, testPostman)
	stdout, _, err = runIfc(t, "collection", "validate", "-", "--json")
	if err != nil {
		t.Fatalf("collection validate - --json: %v\n%s", err, stdout)
	}
	var rep struct {
		File string `json:"file"`
	}
	if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
		t.Fatalf("%v\n%s", err, stdout)
	}
	if rep.File != "-" {
		t.Fatalf("file = %q, want -", rep.File)
	}
}

// A second, compatible spec: same type, one operation removed, so comparing
// the two gives a breaking change.
const testOpenAPIOld = `openapi: 3.1.0
info: {title: Pets, version: 1.0.0}
paths:
  /cats:
    get: {operationId: listCats, responses: {'200': {description: ok}}}
  /dogs:
    get: {operationId: listDogs, responses: {'200': {description: ok}}}
`

// R2: ifc lint FILE --baseline - takes the baseline from the pipe.
func TestStdin_BaselineFromStdin(t *testing.T) {
	t.Chdir(t.TempDir())
	spec := writeTemp(t, "api.yaml", testOpenAPI)
	pipeStdin(t, testOpenAPIOld)

	stdout, _, err := runIfc(t, "lint", spec, "--baseline", "-", "--json")
	if err != nil {
		t.Fatalf("lint --baseline -: %v\n%s", err, stdout)
	}
	var rep struct {
		Interfaces []struct {
			Baseline *struct {
				Source string `json:"source"`
				Path   string `json:"path"`
			} `json:"baseline"`
			Compare *struct {
				Breaking bool `json:"breaking"`
			} `json:"compare"`
		} `json:"interfaces"`
	}
	if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
		t.Fatalf("%v\n%s", err, stdout)
	}
	if len(rep.Interfaces) != 1 {
		t.Fatalf("got %d reports", len(rep.Interfaces))
	}
	b := rep.Interfaces[0].Baseline
	if b == nil || b.Source != "file" || b.Path != "-" {
		t.Fatalf("baseline = %+v, want source file, path -", b)
	}
	if c := rep.Interfaces[0].Compare; c == nil || !c.Breaking {
		t.Fatalf("compare = %+v, want a breaking change against the piped baseline", c)
	}
}

// R2: a piped baseline is read once and used for every target, given by path or
// taken from ifc.yaml.
func TestStdin_BaselineForEveryTarget(t *testing.T) {
	const twoOwned = `own:
  - name: cats
    path: cats.yaml
  - name: pets
    path: pets.yaml
`
	for _, args := range [][]string{
		{"lint", "cats.yaml", "pets.yaml", "--baseline", "-", "--json"},
		{"lint", "--baseline", "-", "--json"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			freshCheckout(t, twoOwned, map[string]string{"cats.yaml": testOpenAPI, "pets.yaml": testOpenAPI})
			pipeStdin(t, testOpenAPIOld)

			stdout, _, err := runIfc(t, args...)
			if err != nil {
				t.Fatalf("%v\n%s", err, stdout)
			}
			var rep struct {
				Interfaces []struct {
					Path    string `json:"path"`
					Compare *struct {
						Breaking bool `json:"breaking"`
					} `json:"compare"`
				} `json:"interfaces"`
			}
			if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
				t.Fatalf("%v\n%s", err, stdout)
			}
			if len(rep.Interfaces) != 2 {
				t.Fatalf("got %d reports, want 2", len(rep.Interfaces))
			}
			for _, r := range rep.Interfaces {
				if r.Compare == nil || !r.Compare.Breaking {
					t.Errorf("%s: compare = %+v, want a breaking change against the piped baseline", r.Path, r.Compare)
				}
			}
		})
	}
}

// R2: ifc collection validate FILE --interface - takes the interface from the pipe.
func TestStdin_InterfaceFromStdin(t *testing.T) {
	t.Chdir(t.TempDir())
	coll := writeTemp(t, "pets.postman.json", testPostman)
	pipeStdin(t, testOpenAPI)

	stdout, _, err := runIfc(t, "collection", "validate", coll, "--interface", "-", "--json")
	if err != nil {
		t.Fatalf("collection validate --interface -: %v\n%s", err, stdout)
	}
	var rep struct {
		Valid    bool `json:"valid"`
		Findings []struct {
			RuleID string `json:"ruleId"`
		} `json:"findings"`
	}
	if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
		t.Fatalf("%v\n%s", err, stdout)
	}
	// The collection asks for GET /pets, which the piped interface does not have.
	if !rep.Valid || len(rep.Findings) != 1 || rep.Findings[0].RuleID != "collection-unknown-operation" {
		t.Fatalf("report = %+v, want the cross-check against the piped interface", rep)
	}
}

// R3: standard input can be read once, so only one input may be "-".
func TestStdin_OnlyOneDash(t *testing.T) {
	t.Chdir(t.TempDir())

	for _, tc := range []struct {
		name string
		args []string
	}{
		{"compare both sides", []string{"compare", "-", "-"}},
		{"lint target and baseline", []string{"lint", "-", "--baseline", "-"}},
		{"lint two targets", []string{"lint", "-", "-"}},
		{"collection and interface", []string{"collection", "validate", "-", "--interface", "-"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Enough bytes for both reads, if the command wrongly tried.
			pipeStdin(t, testOpenAPI+testOpenAPI)
			_, _, err := runIfc(t, tc.args...)
			if err == nil {
				t.Fatal("want an error, got none")
			}
			if !strings.Contains(err.Error(), "only one input can be -") {
				t.Fatalf("err = %v, want only one input can be -", err)
			}
		})
	}
}

// R4: an empty pipe says so, instead of a confusing parse error.
func TestStdin_Empty(t *testing.T) {
	t.Chdir(t.TempDir())
	spec := writeTemp(t, "api.yaml", testOpenAPI)

	for _, tc := range []struct {
		name string
		args []string
	}{
		{"lint", []string{"lint", "-"}},
		{"compare before", []string{"compare", "-", spec}},
		{"compare after", []string{"compare", spec, "-"}},
		{"lint baseline", []string{"lint", spec, "--baseline", "-"}},
		{"collection validate", []string{"collection", "validate", "-"}},
	} {
		for _, in := range []string{"", "   \n\t\n"} {
			t.Run(tc.name, func(t *testing.T) {
				pipeStdin(t, in)
				stdout, _, err := runIfc(t, tc.args...)
				if err == nil {
					t.Fatalf("want an error, got none\n%s", stdout)
				}
				// lint puts per-target errors in the report, not in err.
				msg := err.Error() + stdout
				if !strings.Contains(msg, "nothing on standard input") {
					t.Fatalf("err = %v, stdout = %s, want nothing on standard input", err, stdout)
				}
			})
		}
	}
}

// R5: --hub and --gate need an owned interface with a ref, which a pipe can
// never be, so "-" is refused before the hub is contacted.
func TestStdin_HubRejectsDash(t *testing.T) {
	for _, args := range [][]string{
		{"lint", "-", "--hub"},
		{"lint", "-", "--gate", "push"},
		{"lint", "api/v0.yaml", "-", "--hub"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			hub := newFakeHub()
			startHub(t, hub)
			freshCheckout(t, ciIfcYAML, map[string]string{"api/v0.yaml": testOpenAPI})
			pipeStdin(t, testOpenAPI)

			_, _, err := runIfc(t, args...)
			if err == nil {
				t.Fatal("want an error, got none")
			}
			if !strings.Contains(err.Error(), "--hub") || !strings.Contains(err.Error(), "-") {
				t.Fatalf("err = %v, want it to name - and --hub", err)
			}
			if got := hub.requests(); len(got) != 0 {
				t.Fatalf("hub was contacted: %v", got)
			}
		})
	}
}
