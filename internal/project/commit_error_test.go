package project

import "testing"

func TestCommitErrorPrefix(t *testing.T) {
	for _, tc := range []struct {
		own  Owned
		want string
	}{
		{Owned{Name: "rest-api"}, `error committing "rest-api"`},
		{Owned{Name: "rest-api", Ref: "ifc7.dev/i/x/rest-api"}, `error committing "rest-api" (ifc7.dev/i/x/rest-api)`},
	} {
		if got := commitErrorPrefix(tc.own); got != tc.want {
			t.Errorf("commitErrorPrefix(%+v) = %q, want %q", tc.own, got, tc.want)
		}
	}
}
