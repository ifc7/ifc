package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/spf13/cobra"

	"github.com/ifc7/ifc/internal"
	"github.com/ifc7/ifc/internal/client"
	"github.com/ifc7/ifc/internal/pkg/auth"
	"github.com/ifc7/ifc/internal/pkg/crash"
	"github.com/ifc7/ifc/internal/pkg/httperr"
	"github.com/ifc7/ifc/internal/ui"
)

// Exit statuses. exitCode maps every error to one of these, so a pipeline or an
// agent can tell "retry later" from "fix your config". The codes are a stable
// contract: see exitStatuses.
const (
	// ExitOK means the command did everything it was asked to.
	ExitOK = 0
	// ExitFailure is a general error: any failure that no other code describes.
	ExitFailure = 1
	// ExitUsage means the command line was wrong.
	ExitUsage = 2
	// ExitPolicy means a check ran and failed: a lint gate blocked or a collection is invalid.
	ExitPolicy = 3
	// ExitAuth means credentials are missing, rejected or lack permission.
	ExitAuth = 4
	// ExitUnavailable means the hub could not be reached or could not serve the request.
	ExitUnavailable = 5
	// ExitInternal means ifc itself failed: a recovered panic, which is a bug.
	ExitInternal = 6
	// ExitPartial means the command completed with one or more interfaces skipped.
	ExitPartial = 7
	// ExitInterrupted means Ctrl-C or SIGTERM stopped the command: 128 + SIGINT, as shells report it.
	ExitInterrupted = 130
)

// exitStatus documents one exit status.
type exitStatus struct {
	Code    int
	Meaning string
	Example string
}

// exitStatuses is the exit-status table. ifc --help prints it and the README
// repeats it; TestReadmeExitStatusTable keeps the two in step.
var exitStatuses = []exitStatus{
	{ExitOK, "Success", "Every interface pushed or up to date; lint passed"},
	{ExitFailure, "General error", "Unreadable file, invalid ifc.yaml, any failure that does not fit another code"},
	{ExitUsage, "Incorrect usage", "Unknown command or flag, wrong number of arguments"},
	{ExitPolicy, "Policy failure", "Lint gate blocked, collection invalid"},
	{ExitAuth, "Authentication or permission", "Not logged in, login expired, IFC_TOKEN rejected, HTTP 401 or 403"},
	{ExitUnavailable, "Hub unavailable", "Connection failure, timeout, HTTP 429 or 5xx"},
	{ExitInternal, "Internal error", "A crash, which is a bug in ifc"},
	{ExitPartial, "Partial completion", "Push skipped one or more interfaces"},
	{ExitInterrupted, "Interrupted", "Ctrl-C or SIGTERM stopped the command"},
}

// exitStatusStability is the compatibility promise for the table.
const exitStatusStability = `These codes are stable: a code keeps its meaning in later releases. New codes
may be added, so treat any non-zero code you do not recognize as a failure.`

// exitStatusHelp is the exit-status section of ifc --help.
func exitStatusHelp() string {
	var b strings.Builder
	b.WriteString("Exit status:\n")
	for _, s := range exitStatuses {
		_, _ = fmt.Fprintf(&b, "  %-4d %s: %s\n", s.Code, s.Meaning, s.Example)
	}
	b.WriteString("\n")
	b.WriteString(exitStatusStability)
	return b.String()
}

// ExitError is an error with its own exit status.
type ExitError struct {
	Code int
	Err  error
}

func (e *ExitError) Error() string { return e.Err.Error() }
func (e *ExitError) Unwrap() error { return e.Err }

// UsageError is a mistake on the command line. It exits with ExitUsage.
type UsageError struct {
	Err error
}

func (e *UsageError) Error() string { return e.Err.Error() }
func (e *UsageError) Unwrap() error { return e.Err }

// summaryError reports several failures under one message. Its message is msg
// alone; the failures stay reachable with errors.Is and errors.As.
type summaryError struct {
	msg  string
	errs []error
}

func (e *summaryError) Error() string   { return e.msg }
func (e *summaryError) Unwrap() []error { return e.errs }

// exitCode is the exit status for err. An ExitError's code wins; otherwise the
// status follows from the kind of error. The order matters: a crash or a
// usage error is reported as such whatever it wraps.
func exitCode(err error) int {
	if err == nil {
		return ExitOK
	}
	var ee *ExitError
	if errors.As(err, &ee) && ee.Code != 0 {
		return ee.Code
	}
	var pe *crash.PanicError
	if errors.As(err, &pe) {
		return ExitInternal
	}
	if isUsageError(err) {
		return ExitUsage
	}
	if isAuthError(err) {
		return ExitAuth
	}
	if isUnavailable(err) {
		return ExitUnavailable
	}
	return ExitFailure
}

// commonExitCode is the exit status shared by every error in errs, or
// ExitFailure when they differ. A crash is the exception: one is enough for
// ExitInternal, so a bug in ifc is never hidden behind another failure.
func commonExitCode(errs []error) int {
	for _, err := range errs {
		if exitCode(err) == ExitInternal {
			return ExitInternal
		}
	}
	code := ExitFailure
	for i, err := range errs {
		c := exitCode(err)
		if err == nil {
			c = ExitFailure
		}
		if i > 0 && c != code {
			return ExitFailure
		}
		code = c
	}
	return code
}

// isAuthError reports whether err means a hub call failed for lack of valid
// credentials or permission.
func isAuthError(err error) bool {
	if errors.Is(err, client.ErrTokenRejected) ||
		errors.Is(err, auth.ErrLoginRequired) ||
		errors.Is(err, auth.ErrCredentialsNotFound) {
		return true
	}
	se, ok := httperr.As(err)
	return ok && se.IsAuth()
}

// isUnavailable reports whether err means the hub could not answer: a network
// failure or timeout, or HTTP 429 or 5xx.
//
// It matches concrete network error types, not the net.Error interface: other
// errors satisfy that interface too, such as context.DeadlineExceeded from a
// lint plugin's local time budget, and *fs.PathError for a missing file.
func isUnavailable(err error) bool {
	if se, ok := httperr.As(err); ok {
		return se.IsUnavailable()
	}
	var (
		ue  *url.Error // any failure of an HTTP request, including its timeout
		ope *net.OpError
		dns *net.DNSError
	)
	return errors.As(err, &ue) || errors.As(err, &ope) || errors.As(err, &dns)
}

// cobraUsagePrefixes start the messages of usage errors that cobra creates and
// returns as plain errors: unknown commands and unmet flag constraints.
var cobraUsagePrefixes = []string{
	"unknown command ",
	"required flag(s) ",
	"if any flags in the group ",
	"at least one of the flags in the group ",
}

func isUsageError(err error) bool {
	var ue *UsageError
	if errors.As(err, &ue) {
		return true
	}
	msg := err.Error()
	for _, p := range cobraUsagePrefixes {
		if strings.HasPrefix(msg, p) {
			return true
		}
	}
	return false
}

var prepareOnce sync.Once

// runningCmd is the command whose Run or RunE was called last. It names the
// command when that command panics, which ExecuteC cannot report.
var runningCmd *cobra.Command

// prepareCommands readies root and its subcommands for execute, once, after
// every init has added its command: flag-parsing and argument-count errors
// become UsageErrors, and each command records itself in runningCmd.
func prepareCommands(root *cobra.Command) {
	prepareOnce.Do(func() {
		root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
			return &UsageError{Err: err}
		})
		walkCommands(root, prepareCommand)
	})
}

func walkCommands(c *cobra.Command, fn func(*cobra.Command)) {
	fn(c)
	for _, sub := range c.Commands() {
		walkCommands(sub, fn)
	}
}

func prepareCommand(c *cobra.Command) {
	if validate := c.Args; validate != nil {
		c.Args = func(c *cobra.Command, args []string) error {
			if err := validate(c, args); err != nil {
				return &UsageError{Err: err}
			}
			return nil
		}
	}
	if run := c.Run; run != nil {
		c.Run = func(c *cobra.Command, args []string) {
			runningCmd = c
			run(c, args)
		}
	}
	if runE := c.RunE; runE != nil {
		c.RunE = func(c *cobra.Command, args []string) error {
			runningCmd = c
			return runE(c, args)
		}
	}
}

// reportError prints err and, when there is one, a hint at what to do next.
// cmd is the command that ran; it is nil if ifc failed before choosing one.
func reportError(w io.Writer, cmd *cobra.Command, err error, code int) {
	_, _ = fmt.Fprintln(w, ui.ApplyTo(w, ui.Error, fmt.Sprintf("Error: %v", err)))
	if h := errorHint(cmd, err, code); h != "" {
		_, _ = fmt.Fprintln(w, h)
	}
	var pe *crash.PanicError
	if errors.As(err, &pe) && verboseRequested(cmd) {
		_, _ = fmt.Fprintf(w, "\n%s", pe.Stack)
	}
}

// reportIssueURL is where bugs in ifc are reported.
const reportIssueURL = "https://github.com/ifc7/ifc/issues"

// errorHint is the next step for an error with exit status code, or "" when
// the message already says it or there is nothing to add.
func errorHint(cmd *cobra.Command, err error, code int) string {
	switch code {
	case ExitUsage:
		path := "ifc"
		if cmd != nil {
			path = cmd.CommandPath()
		}
		return fmt.Sprintf("Run '%s --help' for usage.", path)
	case ExitAuth:
		if errors.Is(err, client.ErrTokenRejected) {
			return fmt.Sprintf("Check that %s is current, or unset it to use the login saved by 'ifc login'.", internal.EnvToken)
		}
		if se, ok := httperr.As(err); ok && se.StatusCode == http.StatusForbidden {
			return fmt.Sprintf("The current login or %s does not have permission for this; check your access on the hub.", internal.EnvToken)
		}
		if strings.Contains(err.Error(), "ifc login") {
			return ""
		}
		return fmt.Sprintf("Run 'ifc login', or set %s.", internal.EnvToken)
	case ExitUnavailable:
		hub := internal.DefaultHubURL
		if u, err := internal.HubURL(); err == nil {
			hub = u.String()
		}
		if se, ok := httperr.As(err); ok && se.StatusCode == http.StatusTooManyRequests {
			return fmt.Sprintf("The hub at %s is limiting requests; try again later.", hub)
		}
		return fmt.Sprintf("The hub at %s is unavailable; check your network connection, or try again later.", hub)
	case ExitInternal:
		h := fmt.Sprintf("This is a bug in ifc. Please report it at %s with the command you ran and the output of 'ifc --version'.", reportIssueURL)
		if !verboseRequested(cmd) && hasVerboseFlag(cmd) {
			h += " Run the command again with --verbose to include the stack trace."
		}
		return h
	}
	return ""
}

// hasVerboseFlag reports whether cmd has a --verbose flag of its own or inherited.
func hasVerboseFlag(cmd *cobra.Command) bool {
	return cmd != nil && cmd.Flags().Lookup("verbose") != nil
}

// verboseRequested reports whether --verbose was given to cmd.
func verboseRequested(cmd *cobra.Command) bool {
	if !hasVerboseFlag(cmd) {
		return false
	}
	return cmd.Flags().Lookup("verbose").Value.String() == "true"
}

// execute runs root with ctx, prints any error to stderr and returns the exit
// status. A panic in the command's goroutine is reported as an internal error,
// and a command stopped because ctx was canceled (Ctrl-C) as interrupted.
func execute(ctx context.Context, root *cobra.Command, stderr io.Writer) int {
	prepareCommands(root)
	runningCmd = nil
	var cmd *cobra.Command
	err := func() (err error) {
		defer crash.Recover(&err)
		cmd, err = root.ExecuteContextC(ctx)
		return err
	}()
	err = interruptedError(ctx, err)
	if cmd == nil {
		cmd = runningCmd
	}
	if err == nil {
		return ExitOK
	}
	code := exitCode(err)
	reportError(stderr, cmd, err, code)
	return code
}
