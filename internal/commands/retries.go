package commands

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/ifc7/ifc/internal"
	"github.com/ifc7/ifc/internal/httpx"
)

const (
	retriesFlag = "retries"
	// maxRetries keeps a typo such as --retries 100 from waiting for minutes.
	maxRetries = 10
)

// resolveRetries picks how many times a failed safe request is retried: the --retries
// flag when it was given, otherwise $IFC_RETRIES, otherwise httpx.DefaultRetries.
func resolveRetries(flagSet bool, flag int, env string) (int, error) {
	n, source, raw := flag, "--"+retriesFlag, strconv.Itoa(flag)
	if !flagSet {
		env = strings.TrimSpace(env)
		if env == "" {
			return httpx.DefaultRetries, nil
		}
		var err error
		if n, err = strconv.Atoi(env); err != nil {
			return 0, fmt.Errorf("invalid %s %q: want a whole number from 0 to %d", internal.EnvRetries, env, maxRetries)
		}
		source, raw = internal.EnvRetries, env
	}
	if n < 0 || n > maxRetries {
		return 0, fmt.Errorf("invalid %s %q: want a whole number from 0 to %d", source, raw, maxRetries)
	}
	return n, nil
}

// applyRetries runs before every command and sets the retry count for the hub clients
// the command creates.
func applyRetries(cmd *cobra.Command, _ []string) error {
	flag, err := cmd.Flags().GetInt(retriesFlag)
	if err != nil {
		return err
	}
	n, err := resolveRetries(cmd.Flags().Changed(retriesFlag), flag, os.Getenv(internal.EnvRetries))
	if err != nil {
		return err
	}
	httpx.Retries = n
	return nil
}
