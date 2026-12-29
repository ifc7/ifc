package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const addTestSpec = "openapi: 3.0.3\ninfo: {title: orders, version: \"1\"}\npaths: {}\n"

const addTestConfig = `use: []
own:
    - name: orders
      ref: ""
      path: orders.yaml
`

func TestAdd_RepeatIsNoOp(t *testing.T) {
	for name, path := range map[string]func(dir string) string{
		"same path":     func(string) string { return "orders.yaml" },
		"dot path":      func(string) string { return "./orders.yaml" },
		"absolute path": func(dir string) string { return filepath.Join(dir, "orders.yaml") },
	} {
		t.Run(name, func(t *testing.T) {
			isolateNoAuth(t)
			freshCheckout(t, addTestConfig, map[string]string{"orders.yaml": addTestSpec})
			dir, err := os.Getwd()
			if err != nil {
				t.Fatal(err)
			}

			stdout, stderr, err := runIfc(t, "add", path(dir), "orders", "--non-interactive")
			wantNoOp(t, addTestConfig, stdout, stderr, err, `orders.yaml is already added as "orders"`)
		})
	}
}

func TestAdd_ConflictFails(t *testing.T) {
	for name, tc := range map[string]struct {
		path, ifcName, want string
	}{
		"name used for another file":           {"payments.yaml", "orders", `name "orders" is already used for orders.yaml`},
		"file added under another name":        {"orders.yaml", "orders2", `orders.yaml is already added as "orders"`},
		"same file written in another way":     {"./orders.yaml", "orders2", `orders.yaml is already added as "orders"`},
		"repeat, but the file is missing":      {"gone.yaml", "gone", "file gone.yaml does not exist"},
		"repeat, but the path is now a folder": {"folder", "folder", "is a directory"},
	} {
		t.Run(name, func(t *testing.T) {
			isolateNoAuth(t)
			config := addTestConfig + "    - name: gone\n      ref: \"\"\n      path: gone.yaml\n    - name: folder\n      ref: \"\"\n      path: folder\n"
			freshCheckout(t, config, map[string]string{"orders.yaml": addTestSpec, "payments.yaml": addTestSpec})
			if err := os.Mkdir("folder", 0o755); err != nil {
				t.Fatal(err)
			}

			_, _, err := runIfc(t, "add", tc.path, tc.ifcName, "--non-interactive")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if after := readConfigFile(t); after != config {
				t.Errorf("ifc.yaml changed:\n%s", after)
			}
		})
	}
}
