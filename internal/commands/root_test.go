package commands

import "testing"

func TestResolveDebug(t *testing.T) {
	for name, tc := range map[string]struct {
		flagSet bool
		flag    bool
		env     string
		exp     bool
		expErr  string
	}{
		"nothing set":         {},
		"env 1":               {env: "1", exp: true},
		"env true":            {env: "true", exp: true},
		"env spaces":          {env: " 1 ", exp: true},
		"env blank":           {env: "  "},
		"env 0":               {env: "0"},
		"env false":           {env: "false"},
		"flag":                {flagSet: true, flag: true, exp: true},
		"flag false wins":     {flagSet: true, env: "1"},
		"flag wins on bad":    {flagSet: true, flag: true, env: "maybe", exp: true},
		"bad env":             {env: "maybe", expErr: `invalid IFC_DEBUG "maybe": want 1 or 0`},
		"flag false, env off": {flagSet: true, env: "0"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := resolveDebug(tc.flagSet, tc.flag, tc.env)
			msg := ""
			if err != nil {
				msg = err.Error()
			}
			if msg != tc.expErr || got != tc.exp {
				t.Fatalf("got %v, %q; want %v, %q", got, msg, tc.exp, tc.expErr)
			}
		})
	}
}
