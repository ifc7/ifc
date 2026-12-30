package commands

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/ifc7/ifc/internal/project"
)

var fetchCmd = &cobra.Command{
	Use:   "fetch",
	Short: "Pull tracked interfaces from the hub into the local manifest",
	Long: `
Fetch interface metadata and revisions from the hub into .ifc/manifest.json
for every tracked entry in ifc.yaml (use list, and owned interfaces with a ref).

With --owned, fetches only owned interfaces that have a ref and skips the use
list (as in CI, where the token may not read other owners' interfaces).

Requires login or IFC_TOKEN. Does not take arguments.
`,
	Args: cobra.NoArgs,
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
		owned, err := cmd.Flags().GetBool("owned")
		if err != nil {
			return err
		}
		err = proj.Fetch(cmd.Context(), project.FetchParams{Owned: owned})
		if err != nil {
			return fmt.Errorf("error fetching interfaces: %w", err)
		}
		err = saveProject(proj)
		if err != nil {
			return fmt.Errorf("error writing project changes: %w", err)
		}
		return nil
	},
}

func init() {
	fetchCmd.Flags().Bool("owned", false, "fetch only owned interfaces that have a ref")
	rootCmd.AddCommand(fetchCmd)
}
