package commands

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/ifc7/ifc/internal"
	"github.com/ifc7/ifc/internal/httpx"
	"github.com/ifc7/ifc/internal/project"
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
	Version:           internal.BuildVersion,
	SilenceUsage:      true,
	SilenceErrors:     true,
	PersistentPreRunE: beforeEachCommand,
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
	// Ctrl-C or SIGTERM cancels the command's context, so hub calls stop and the
	// command returns; ifc then exits with ExitInterrupted.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	// After the first signal, restore the default handling: a second Ctrl-C kills ifc
	// at once if a command does not stop.
	context.AfterFunc(ctx, stop)
	code := execute(ctx, rootCmd, os.Stderr)
	stop()
	os.Exit(code)
}

// beforeEachCommand sets up logging (--verbose) and reads the network settings shared by every command.
func beforeEachCommand(cmd *cobra.Command, args []string) error {
	configureLogging(cmd)
	if err := applyRetries(cmd, args); err != nil {
		return &UsageError{Err: err}
	}
	if err := applyTimeout(cmd, args); err != nil {
		return &UsageError{Err: err}
	}
	return nil
}

// saveError is a failure to write the project files. interruptedError looks for it.
type saveError struct {
	err error
}

func (e *saveError) Error() string { return e.err.Error() }
func (e *saveError) Unwrap() error { return e.err }

// saveProject writes the project files. Every command that saves uses it, so
// that a failure is still reported after Ctrl-C.
func saveProject(proj *project.Project) error {
	if err := proj.Write(); err != nil {
		return &saveError{err: err}
	}
	return nil
}

// interruptedError turns the error of a command stopped by a signal into an
// "interrupted" error with exit status ExitInterrupted. ctx is the signal context.
// The canceled call itself is only noise, but a failure to save the project files
// is kept: the hub may already have changes that the files do not show.
// A command that finished without an error keeps its success.
func interruptedError(ctx context.Context, err error) error {
	if err == nil || ctx.Err() == nil {
		return err
	}
	msg := errors.New("interrupted")
	var se *saveError
	if errors.As(err, &se) {
		msg = fmt.Errorf("interrupted; also failed to write project changes: %w", se)
	}
	return &ExitError{Code: ExitInterrupted, Err: msg}
}

func init() {
	rootCmd.CompletionOptions.HiddenDefaultCmd = true
	rootCmd.PersistentFlags().Bool(nonInteractiveFlag, false,
		"never prompt; fail where input is needed (implied when CI=true or stdin is not a terminal)")
	rootCmd.PersistentFlags().BoolVar(&ui.NoColor, "no-color", false,
		"disable colored output (also NO_COLOR=1 or TERM=dumb)")
	rootCmd.PersistentFlags().Bool(verboseFlag, false, "enable verbose debug logging to stderr")
	rootCmd.PersistentFlags().Duration(timeoutFlag, 0,
		"stop the command after this long, e.g. 90s or 5m; 0 means no limit (env IFC_TIMEOUT)")
	rootCmd.PersistentFlags().Int(retriesFlag, httpx.DefaultRetries,
		"retry a failed read from the hub this many times, 0 to 10 (env IFC_RETRIES)")
	//cobra.OnInitialize(initConfig)
	//rootCmd.PersistentFlags().StringVar(&cfgFile, "config", "", "config file (default is ./ifc/config.yaml)")
}
