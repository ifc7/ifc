package commands

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/ifc7/ifc/internal/project"
	"github.com/ifc7/ifc/internal/ui"
)

var useCmd = &cobra.Command{
	Use:   "use <ref>",
	Short: "Track a remote hub interface in this project",
	Long: `
Add an externally owned interface from the hub to the use list in ifc.yaml.

Arguments:
  ref  Hub reference: ifc7.dev/i/<owner>/<name> or interface_<id>

Resolves the ref against the hub (requires login). Run ifc fetch to pull
metadata into .ifc/manifest.json.

Using the same ref again changes nothing and exits 0.
`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		unlock, err := lockProject()
		if err != nil {
			return err
		}
		defer unlock()
		proj, err := project.Load()
		if err != nil {
			return fmt.Errorf("error loading project config: %w", err)
		}
		err = proj.Use(cmd.Context(), project.UseParams{
			Ref: args[0],
		})
		if errors.Is(err, project.ErrUnchanged) {
			ui.Finfoln(cmd.ErrOrStderr(), "%v", err)
			return nil
		}
		if err != nil {
			return fmt.Errorf("error using remote interfaces: %w", err)
		}
		err = saveProject(proj)
		if err != nil {
			return fmt.Errorf("error writing project changes: %w", err)
		}
		return nil
	},
}

func init() {
	rootCmd.AddCommand(useCmd)
}
