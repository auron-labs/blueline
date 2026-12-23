package cli

import (
	"blueline/internal/daemon"
	"blueline/internal/daemon/server"
	"blueline/internal/extapi"
	"blueline/internal/toolbus"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/auron-labs/mygo/framework/errorreport"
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
exits after 30 minutes without one, saving designs with unsaved edits. Started
with --serve it also serves the Blueline editor to web browsers and stays until
stopped.`,
	}
	cmd.AddCommand(newDaemonRunCmd(), newDaemonStartCmd(), newDaemonStopCmd(), newDaemonStatusCmd())
	return cmd
}

func newDaemonRunCmd() *cobra.Command {
	var opts serveOptions
	cmd := &cobra.Command{
		Use:   "run [--serve [--host host] [--port port]]",
		Short: "Run the background process in the foreground",
		Long: `Runs the background process until it is idle or told to stop. It exits at once,
successfully, when another process already runs the tool host.

With --serve it also serves the Blueline editor to web browsers at
http://host:port, and never exits for being idle. It takes over from a running
background process, and fails when the Blueline app runs the tool host. Anyone
who can reach the address can read and change your projects, so keep the
default host unless you trust the network.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return runDaemon(cmd, &opts) },
	}
	cmd.Flags().BoolVar(&opts.serve, "serve", false, "also serve the web UI")
	opts.addFlags(cmd)
	return cmd
}

// runDaemon is the one path of `daemon run` and `serve`.
func runDaemon(cmd *cobra.Command, opts *serveOptions) error {
	name := cmd.CommandPath()
	if err := opts.check(cmd); err != nil {
		return failed(name, err)
	}
	var err error
	if opts.serve {
		err = serve(cmd.Context(), opts)
	} else {
		err = server.Run(extapi.DefaultAddr)
	}
	if err != nil {
		errorreport.Capture(err, "runDaemon", "cli")
		return failed(name, err)
	}
	return nil
}

func newDaemonStartCmd() *cobra.Command {
	var opts serveOptions
	cmd := &cobra.Command{
		Use:   "start [--serve [--host host] [--port port]]",
		Short: "Make sure the app or the background process is running tool calls",
		Long: `Makes sure the app or the background process runs tool calls, starting the
background process if not.

With --serve it starts the background process serving the Blueline editor at
http://host:port, taking over from a running one. See ` + "`daemon run`" + `.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := opts.check(cmd); err != nil {
				return failed("daemon start", err)
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), startWait)
			defer cancel()
			var st toolbus.Status
			var err error
			if opts.serve {
				st, err = startServing(ctx, &opts)
			} else {
				st, err = daemon.EnsureStarted(ctx)
			}
			if err != nil {
				return failed("daemon start", err)
			}
			fmt.Println(describeOwner(st))
			return nil
		},
	}
	cmd.Flags().BoolVar(&opts.serve, "serve", false, "also serve the web UI")
	opts.addFlags(cmd)
	return cmd
}

// startServing checks the address is free, as the new process would not be
// able to report it, then starts the serving daemon.
func startServing(ctx context.Context, opts *serveOptions) (toolbus.Status, error) {
	if st, err := daemon.Owner(ctx); err != nil || st.URL == "" {
		ln, err := listen(ctx, opts)
		if err != nil {
			return toolbus.Status{}, err
		}
		_ = ln.Close()
	}
	return daemon.StartServing(ctx, opts.host, opts.port)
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
	out := fmt.Sprintf("%s (pid %d, build %s)", st.Owner, st.PID, st.Build)
	if st.URL != "" {
		out += "\nweb UI: " + st.URL
	}
	return out
}
