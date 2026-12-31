package commands

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/ifc7/ifc/internal"
	"github.com/ifc7/ifc/internal/pkg/auth"
	"github.com/ifc7/ifc/internal/ui"
)

var loginCmd = &cobra.Command{
	Use:   "login",
	Short: "Authenticate with the ifc7.dev hub",
	Long: `
Obtain API credentials for ifc7.dev via browser device login.

Can be run from any directory; does not require an initialized project.
Stores credentials in the user config directory for fetch and push. Prints a
URL to open and complete authentication. Needs an interactive terminal: with
--non-interactive, CI=true or no terminal on stdin it fails at once; set IFC_TOKEN
in CI instead.
`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if nonInteractive(cmd) {
			// The device flow needs a person to open a URL; in CI it would only wait
			// until the code expires.
			return fmt.Errorf("ifc login needs an interactive terminal; in CI set %s to an access token instead", internal.EnvToken)
		}
		err := deviceLogin(cmd.Context())
		if err != nil {
			return fmt.Errorf("failed to login: %w", err)
		}
		ui.Fsuccessln(cmd.ErrOrStderr(), "Logged in successfully.")
		return nil
	},
}

// deviceLogin runs the browser device flow and stores the credentials. Tests replace it.
var deviceLogin = func(ctx context.Context) error {
	client, err := auth.NewCredentialsService()
	if err != nil {
		return fmt.Errorf("failed to initialize credentials service: %w", err)
	}
	return client.Login(ctx)
}

func init() {
	rootCmd.AddCommand(loginCmd)
}
