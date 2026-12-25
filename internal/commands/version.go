package commands

import (
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/ifc7/ifc/internal"
)

var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Print the ifc version",
	Long: `
Print the ifc version, the same line as ifc --version.

--json prints one JSON object with the version, commit hash and build time.
Works anywhere; needs no project and no login. Does not take arguments.
`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		asJSON, err := cmd.Flags().GetBool("json")
		if err != nil {
			return err
		}
		if asJSON {
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			return enc.Encode(buildInfo{
				Version:   internal.BuildVersion,
				Commit:    internal.GitCommit,
				BuildTime: internal.BuildTime,
			})
		}
		root := cmd.Root()
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s version %s\n", root.Name(), root.Version)
		return err
	},
}

// buildInfo is what `ifc version --json` prints.
type buildInfo struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	BuildTime string `json:"buildTime"`
}

func init() {
	versionCmd.Flags().Bool("json", false, "print a JSON object to stdout")
	rootCmd.AddCommand(versionCmd)
}
