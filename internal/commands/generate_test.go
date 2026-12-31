package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ifc7/ifc/pkg/plugins/contract"
)

func TestSdkLanguage(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in      string
		want    contract.SdkLanguage
		wantErr bool
	}{
		{"", contract.SdkLanguageGo, false},
		{"go", contract.SdkLanguageGo, false},
		{"Golang", contract.SdkLanguageGo, false},
		{"typescript", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			t.Parallel()
			got, err := sdkLanguage(tt.in)
			if (err != nil) != tt.wantErr || got != tt.want {
				t.Fatalf("sdkLanguage(%q) = %q, %v", tt.in, got, err)
			}
		})
	}
}

// ifc generate - builds the SDK from the pipe. There is no file name to call the
// output directory after, so the default is gen itself; --out still wins.
func TestGenerate_FromStdin(t *testing.T) {
	for _, tt := range []struct {
		name    string
		args    []string
		project bool
		wantDir string
		wantPkg string
	}{
		{"default directory", []string{"generate", "-"}, false, "gen", "gen"},
		{"in a project", []string{"generate", "-"}, true, "gen", "gen"},
		{"--out", []string{"generate", "-", "--out", "sdk"}, false, "sdk", "sdk"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.project {
				freshCheckout(t, ciIfcYAML, map[string]string{})
			} else {
				t.Chdir(t.TempDir())
			}
			pipeStdin(t, testOpenAPI)

			stdout, _, err := runIfc(t, tt.args...)
			if err != nil {
				t.Fatalf("%v\n%s", err, stdout)
			}
			for _, name := range []string{"types.gen.go", "server.gen.go", "client.gen.go"} {
				src, err := os.ReadFile(filepath.Join(tt.wantDir, name))
				if err != nil {
					t.Fatalf("%v\n%s", err, stdout)
				}
				if !strings.Contains(string(src), "package "+tt.wantPkg+"\n") {
					t.Errorf("%s is not in package %s", name, tt.wantPkg)
				}
			}
			if _, err := os.Stat(filepath.Join("gen", "-")); !os.IsNotExist(err) {
				t.Errorf("gen/- exists (%v), want no directory named after the dash", err)
			}
		})
	}
}

// A file named "-" is still a file, with the usual gen/<spec file name>.
func TestGenerate_FileNamedDash(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("-", []byte(testOpenAPI), 0o600); err != nil {
		t.Fatal(err)
	}
	pipeStdin(t, "not a specification at all")

	stdout, _, err := runIfc(t, "generate", "./-")
	if err != nil {
		t.Fatalf("generate ./-: %v\n%s", err, stdout)
	}
	if _, err := os.Stat(filepath.Join("gen", "-", "types.gen.go")); err != nil {
		t.Fatal(err)
	}
}

func TestGenerate_EmptyStdin(t *testing.T) {
	t.Chdir(t.TempDir())
	pipeStdin(t, "")

	_, _, err := runIfc(t, "generate", "-")
	if err == nil || !strings.Contains(err.Error(), "nothing on standard input") {
		t.Fatalf("err = %v, want nothing on standard input", err)
	}
	if _, err := os.Stat("gen"); !os.IsNotExist(err) {
		t.Errorf("gen exists (%v), want nothing written", err)
	}
}
