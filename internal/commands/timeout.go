package commands

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/ifc7/ifc/internal"
)

const timeoutFlag = "timeout"

// cancelCommandTimeout releases the --timeout context of the running command.
// cobra.OnFinalize calls it after every command, whether or not it failed.
var cancelCommandTimeout context.CancelFunc = func() {}

func init() {
	cobra.OnFinalize(func() { cancelCommandTimeout() })
}

// resolveTimeout picks the limit for the whole command: the --timeout flag when it was
// given, otherwise $IFC_TIMEOUT, otherwise 0 (no limit).
func resolveTimeout(flagSet bool, flag time.Duration, env string) (time.Duration, error) {
	if flagSet {
		if flag < 0 {
			return 0, fmt.Errorf("invalid --%s %q: must not be negative", timeoutFlag, flag)
		}
		return flag, nil
	}
	env = strings.TrimSpace(env)
	if env == "" {
		return 0, nil
	}
	d, err := time.ParseDuration(env)
	if err != nil {
		return 0, fmt.Errorf("invalid %s %q: want a duration such as 90s or 5m", internal.EnvTimeout, env)
	}
	if d < 0 {
		return 0, fmt.Errorf("invalid %s %q: must not be negative", internal.EnvTimeout, env)
	}
	return d, nil
}

// applyTimeout runs before every command. With a limit set, it replaces the
// command's context with one that ends after that long.
func applyTimeout(cmd *cobra.Command, _ []string) error {
	flag, err := cmd.Flags().GetDuration(timeoutFlag)
	if err != nil {
		return err
	}
	d, err := resolveTimeout(cmd.Flags().Changed(timeoutFlag), flag, os.Getenv(internal.EnvTimeout))
	if err != nil {
		return err
	}
	if d == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), d)
	cancelCommandTimeout = cancel
	cmd.SetContext(ctx)
	return nil
}
