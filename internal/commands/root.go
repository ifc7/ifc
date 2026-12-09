package commands

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/ifc7/ifc/internal"
)

// rootCmd represents the base command when called without any subcommands
var rootCmd = &cobra.Command{
	Use:   "ifc",
	Short: "Manage software interfaces with the ifc7.dev hub",
	Long: fmt.Sprintf(`
ifc manages OpenAPI and JSON Schema interfaces locally and on ifc7.dev.

Typical flow: init → add/scan → commit → login → push.
Track remote interfaces with use + fetch. Inspect local changes with status/diff.

https://ifc7.dev

%s

Build Version: %s
Git Commit: %s
Build Time: %s`,
		exitStatusHelp(), internal.BuildVersion, internal.GitCommit, internal.BuildTime),
	Version:       internal.BuildVersion,
	SilenceUsage:  true,
	SilenceErrors: true,
}

// Execute adds all child commands to the root command and sets flags appropriately.
// This is called by main.main(). It only needs to happen once to the rootCmd.
// It exits the process with the status exitCode gives the command's error.
func Execute() {
	os.Exit(execute(rootCmd, os.Stderr))
}

func init() {
	rootCmd.CompletionOptions.HiddenDefaultCmd = true
	rootCmd.PersistentFlags().Bool(nonInteractiveFlag, false,
		"never prompt; fail where input is needed (implied when CI=true or stdin is not a terminal)")
	//cobra.OnInitialize(initConfig)
	//rootCmd.PersistentFlags().StringVar(&cfgFile, "config", "", "config file (default is ./ifc/config.yaml)")
}
