package commands

import (
	"fmt"
	"log/slog"
	"os"

	"github.com/spf13/cobra"

	"github.com/ifc7/ifc/internal"
	"github.com/ifc7/ifc/internal/ui"
)

const verboseFlag = "verbose"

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
	PersistentPreRun: func(cmd *cobra.Command, args []string) {
		configureLogging(cmd)
	},
}

func configureLogging(cmd *cobra.Command) {
	level := slog.LevelInfo
	if isVerbose(cmd) {
		level = slog.LevelDebug
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(cmd.ErrOrStderr(), &slog.HandlerOptions{Level: level})))
}

func isVerbose(cmd *cobra.Command) bool {
	v, _ := cmd.Root().PersistentFlags().GetBool(verboseFlag)
	return v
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
	rootCmd.PersistentFlags().BoolVar(&ui.NoColor, "no-color", false,
		"disable colored output (also NO_COLOR=1 or TERM=dumb)")
	rootCmd.PersistentFlags().Bool(verboseFlag, false, "enable verbose debug logging to stderr")
	//cobra.OnInitialize(initConfig)
	//rootCmd.PersistentFlags().StringVar(&cfgFile, "config", "", "config file (default is ./ifc/config.yaml)")
}
