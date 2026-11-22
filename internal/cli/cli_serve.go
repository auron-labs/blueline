package cli

import (
	"blueline/internal/daemon"
	"blueline/internal/errreport"
	"blueline/internal/toolbus"
	"blueline/internal/webapp"
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"github.com/spf13/cobra"
)

// shutdownWait bounds how long serve waits for requests in flight as it stops.
const shutdownWait = 5 * time.Second

func newServeCmd() *cobra.Command {
	var host string
	var port int
	cmd := &cobra.Command{
		Use:   "serve [--host host] [--port port]",
		Short: "Serve the Blueline editor to web browsers",
		Long: `Serves the Blueline editor at http://host:port for a web browser. It works on the
projects in your project list, reading and saving their files on this
machine, and runs agents' tool calls as the background process does: calls
for a project open in a browser run in that browser's editor.

A project is open in one place at a time: the app, one browser tab, or an
agent's tool calls. Anyone who can reach the address can read and change your
projects, so keep the default host unless you trust the network.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if runtime.GOOS == "windows" {
				return failed("serve", errors.New("serving the editor is not available on Windows yet"))
			}
			if err := serve(cmd.Context(), host, port); err != nil {
				errreport.Capture(err)
				return failed("serve", err)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&host, "host", "127.0.0.1", "the address to listen on")
	cmd.Flags().IntVar(&port, "port", 7420, "the port to listen on")
	return cmd
}

func serve(ctx context.Context, host string, port int) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	where := "http://" + ln.Addr().String()
	tmp, err := os.MkdirTemp("", "blueline-web-")
	if err != nil {
		return fmt.Errorf("temporary folder: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()

	var web *webapp.Server
	tools := daemon.NewServer(func(root string) toolbus.Handler { return web.Route(root) })
	web, err = webapp.New(where, tmp, tools)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: web.Handler(), ReadHeaderTimeout: 10 * time.Second}
	toolsDone, serveDone := make(chan error, 1), make(chan error, 1)
	go func() {
		defer errreport.Recover()
		toolsDone <- tools.Run(ctx)
	}()
	go func() {
		defer errreport.Recover()
		web.Run(ctx)
	}()
	go func() {
		defer errreport.Recover()
		if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
			serveDone <- fmt.Errorf("serve: %w", err)
		}
	}()
	fmt.Printf("Blueline is at %s\n", where)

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
		log.Print(err)
	}
	// The tool host saves the designs agents left unsaved as it stops.
	if toolsDone != nil {
		if toolsErr := <-toolsDone; err == nil {
			err = toolsErr
		}
	}
	return err
}
