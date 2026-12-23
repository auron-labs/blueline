package cli

import (
	"blueline/internal/daemon/server"
	"blueline/internal/extapi"
	"blueline/internal/toolbus"
	"blueline/internal/webapp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/framework/logging"
	"github.com/spf13/cobra"
)

// shutdownWait bounds how long serve waits for requests in flight as it stops.
const shutdownWait = 5 * time.Second

// serveOptions are the flags that make a daemon serve the web UI.
type serveOptions struct {
	serve bool
	host  string
	port  int
}

func (o *serveOptions) addFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.host, "host", "127.0.0.1", "the address to serve the web UI on")
	cmd.Flags().IntVar(&o.port, "port", 7420, "the port to serve the web UI on")
}

// check rejects serving flags given without --serve, and serving on Windows.
func (o *serveOptions) check(cmd *cobra.Command) error {
	if !o.serve {
		if cmd.Flags().Changed("host") || cmd.Flags().Changed("port") {
			return errors.New("--host and --port need --serve")
		}
		return nil
	}
	if runtime.GOOS == "windows" {
		return errors.New("serving the editor is not available on Windows yet")
	}
	return nil
}

func (o *serveOptions) addr() string { return net.JoinHostPort(o.host, strconv.Itoa(o.port)) }

// newServeCmd is `daemon run --serve` under its own name.
func newServeCmd() *cobra.Command {
	opts := serveOptions{serve: true}
	cmd := &cobra.Command{
		Use:   "serve [--host host] [--port port]",
		Short: "Serve the Blueline editor to web browsers",
		Long: `Serves the Blueline editor at http://host:port for a web browser. It is the same
as ` + "`daemon run --serve`" + `: the background process, serving the web UI as well, in the
foreground.

It works on the projects in your project list, reading and saving their files on
this machine, and runs agents' tool calls as the background process does: calls
for a project open in a browser run in that browser's editor.

A project is open in one place at a time: the app, one browser tab, or an
agent's tool calls. Anyone who can reach the address can read and change your
projects, so keep the default host unless you trust the network.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runDaemon(cmd, &opts)
		},
	}
	opts.addFlags(cmd)
	return cmd
}

// listen opens the web UI's address, so a bad address fails before the tool
// socket is taken from a running daemon.
func listen(ctx context.Context, opts *serveOptions) (net.Listener, error) {
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", opts.addr())
	if err != nil {
		return nil, fmt.Errorf("listen on %s: %w", opts.addr(), err)
	}
	return ln, nil
}

// serve runs the daemon with the web UI until it is stopped or released.
func serve(ctx context.Context, opts *serveOptions) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	ln, err := listen(ctx, opts)
	if err != nil {
		return err
	}
	where := "http://" + ln.Addr().String()
	tmp, err := os.MkdirTemp("", "blueline-web-")
	if err != nil {
		return fmt.Errorf("temporary folder: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()

	var web *webapp.Server
	tools := server.New(func(root string) toolbus.Handler { return web.Route(root) }, where, extapi.DefaultAddr)
	web, err = webapp.New(where, tmp, tools) //nolint:contextcheck // the server outlives any one request
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: web.Handler(), ReadHeaderTimeout: 10 * time.Second}
	toolsDone, serveDone := make(chan error, 1), make(chan error, 1)
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("serve", "cli")
		toolsDone <- tools.Run(ctx)
	}()
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("serve", "cli")
		web.Run(ctx)
	}()
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("serve", "cli")
		if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
			serveDone <- fmt.Errorf("serve: %w", err)
		}
	}()
	go func() {
		select {
		case <-tools.Ready():
			fmt.Printf("Blueline is at %s\n", where)
		case <-ctx.Done():
		}
	}()

	select {
	case <-ctx.Done():
	case err = <-serveDone:
	case err = <-toolsDone:
		toolsDone = nil
	}
	stop()
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownWait)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logging.ReportUnexpected(shutdownCtx, slog.Default(), "serve", "cli", err)
	}
	// The tool host saves the designs agents left unsaved as it stops.
	if toolsDone != nil {
		if toolsErr := <-toolsDone; err == nil {
			err = toolsErr
		}
	}
	return err
}
