package commands

import (
	"strings"
	"testing"
)

func TestAtMostOneStdin(t *testing.T) {
	for _, tc := range []struct {
		name    string
		inputs  []string
		wantErr bool
	}{
		{"nothing", nil, false},
		{"no dash", []string{"a.yaml", "b.yaml"}, false},
		{"one dash", []string{"-", "b.yaml"}, false},
		{"one dash, flag unset", []string{"-", ""}, false},
		{"dash last", []string{"a.yaml", "-"}, false},
		{"two dashes", []string{"-", "-"}, true},
		{"two of three", []string{"-", "b.yaml", "-"}, true},
		{"three dashes", []string{"-", "-", "-"}, true},
		{"./- is a file", []string{"./-", "-"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := atMostOneStdin(tc.inputs...)
			if tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), "only one input can be -") {
					t.Fatalf("err = %v, want only one input can be -", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v, want none", err)
			}
		})
	}
}
