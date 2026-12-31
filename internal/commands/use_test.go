package commands

import (
	"strings"
	"testing"
)

const useTestConfig = `use:
    - ref: ifc7.dev/i/acme/payments
own:
    - name: orders
      ref: ifc7.dev/i/acme/orders
      path: orders.yaml
`

// A repeat needs no hub: this one answers 401 to everything.
func TestUse_RepeatIsNoOp(t *testing.T) {
	for _, ref := range []string{"ifc7.dev/i/acme/payments", "https://ifc7.dev/i/acme/payments"} {
		t.Run(ref, func(t *testing.T) {
			isolateNoAuth(t)
			requests := startAnonHub(t)
			freshCheckout(t, useTestConfig, map[string]string{"orders.yaml": addTestSpec})

			stdout, stderr, err := runIfc(t, "use", ref)
			wantNoOp(t, useTestConfig, stdout, stderr, err, "ifc7.dev/i/acme/payments is already used")
			if n := len(requests()); n != 0 {
				t.Errorf("%d hub requests, want 0", n)
			}
		})
	}
}

func TestUse_OwnedInterfaceFails(t *testing.T) {
	isolateNoAuth(t)
	startAnonHub(t)
	freshCheckout(t, useTestConfig, map[string]string{"orders.yaml": addTestSpec})

	_, _, err := runIfc(t, "use", "ifc7.dev/i/acme/orders")
	if want := `ifc7.dev/i/acme/orders is owned by this project as "orders"`; err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %v, want %q", err, want)
	}
	if after := readConfigFile(t); after != useTestConfig {
		t.Errorf("ifc.yaml changed:\n%s", after)
	}
}
