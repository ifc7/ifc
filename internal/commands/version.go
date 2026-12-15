package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"runtime"

	"github.com/spf13/cobra"

	"github.com/ifc7/ifc/internal"
)

var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Print version and build information",
	Long: `
Print the ifc version, git commit, build time, Go version and platform.

--json prints them as one JSON object with a schemaVersion field: the version
of the shape of ifc's JSON output, so scripts can check what this binary supports.
Works anywhere; needs no project and no login. Does not take arguments.
`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		asJSON, err := cmd.Flags().GetBool("json")
		if err != nil {
			return err
		}
		info := currentBuildInfo()
		if asJSON {
			enc := json.NewEncoder(cmd.OutOrStdout())
			enc.SetIndent("", "  ")
			return enc.Encode(info)
		}
		return writeVersionText(cmd.OutOrStdout(), info)
	},
}

// buildInfo is what `ifc version` prints. Its JSON keys are part of the contract
// that internal.JSONSchemaVersion versions.
type buildInfo struct {
	SchemaVersion int    `json:"schemaVersion"`
	Version       string `json:"version"`
	Commit        string `json:"commit"`
	BuildTime     string `json:"buildTime"`
	GoVersion     string `json:"goVersion"`
	OS            string `json:"os"`
	Arch          string `json:"arch"`
}

// currentBuildInfo reads the values set at build time (ldflags or Go build info)
// and the runtime this binary was built for.
func currentBuildInfo() buildInfo {
	return buildInfo{
		SchemaVersion: internal.JSONSchemaVersion,
		Version:       internal.BuildVersion,
		Commit:        internal.GitCommit,
		BuildTime:     internal.BuildTime,
		GoVersion:     runtime.Version(),
		OS:            runtime.GOOS,
		Arch:          runtime.GOARCH,
	}
}

func writeVersionText(w io.Writer, info buildInfo) error {
	_, err := fmt.Fprintf(w, "ifc %s\ncommit:     %s\nbuilt:      %s\ngo:         %s\nplatform:   %s/%s\n",
		info.Version, info.Commit, info.BuildTime, info.GoVersion, info.OS, info.Arch)
	return err
}

func init() {
	versionCmd.Flags().Bool("json", false, "print a JSON object to stdout")
	rootCmd.AddCommand(versionCmd)
}
