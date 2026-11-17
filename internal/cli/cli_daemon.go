package cli

import (
	"blueline/internal/daemon"
	"blueline/internal/errreport"
	"blueline/internal/toolbus"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"
)

// startWait bounds `daemon start`, which waits for the background process to
// answer. stopWait bounds `daemon stop`, which waits for it to save and exit.
const (
	startWait = 10 * time.Second
	stopWait  = time.Minute
)

func newDaemonCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "daemon",
		Short: "Manage the background process that runs tool calls without the app",
		Long: `Agents' tool calls run in the Blueline app when it is open, and otherwise in a
background process shared by every agent. It starts when a call needs it and
exits after 30 minutes without one, saving designs with unsaved edits.`,
	}
	cmd.AddCommand(newDaemonRunCmd(), newDaemonStartCmd(), newDaemonStopCmd(), newDaemonStatusCmd())
	return cmd
}

func newDaemonRunCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "run",
		Short: "Run the background process in the foreground",
		Long: `Runs the background process until it is idle or told to stop. It exits at once,
successfully, when another process already runs the tool host.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := daemon.Run(); err != nil {
				errreport.Capture(err)
				return failed(cmd.Name(), err)
			}
			return nil
		},
	}
}

func newDaemonStartCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "start",
		Short: "Make sure the app or the background process is running tool calls",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, cancel := context.WithTimeout(cmd.Context(), startWait)
			defer cancel()
			st, err := daemon.EnsureStarted(ctx)
			if err != nil {
				return failed("daemon start", err)
			}
			fmt.Println(describeOwner(st))
			return nil
		},
	}
}

func newDaemonStopCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "stop",
		Short: "Save and stop the background process",
		Long: `Asks the background process to save designs with unsaved edits and exit, and
waits until it has. It does nothing when the app runs tool calls or when nothing
runs.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, cancel := context.WithTimeout(cmd.Context(), stopWait)
			defer cancel()
			st, err := daemon.Stop(ctx)
			var dial *toolbus.DialError
			switch {
			case errors.As(err, &dial):
				fmt.Println("nothing is running")
			case err != nil:
				return failed("daemon stop", err)
			case st.Owner == toolbus.OwnerApp:
				fmt.Println("the Blueline app runs tool calls; nothing to stop")
			default:
				fmt.Println("stopped")
			}
			return nil
		},
	}
}

func newDaemonStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show what runs tool calls: the app, the background process or nobody",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			st, err := daemon.Owner(cmd.Context())
			var dial *toolbus.DialError
			switch {
			case errors.As(err, &dial):
				fmt.Println("nobody")
			case err != nil:
				return failed("daemon status", err)
			default:
				fmt.Println(describeOwner(st))
			}
			return nil
		},
	}
}

func describeOwner(st toolbus.Status) string {
	return fmt.Sprintf("%s (pid %d, build %s)", st.Owner, st.PID, st.Build)
}
