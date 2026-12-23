// Package cliexit is how blueline-cli's commands end: the exit statuses, a
// failure reported once on stderr and to error reporting, and the interrupt
// that stops a long-running command.
package cliexit

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/auron-labs/mygo/framework/errorreport"
)

// The exit statuses of a command.
const (
	Failed      = 1
	Usage       = 2
	Interrupted = 130
)

// StatusError is returned by a command that has reported its outcome and only
// needs the process to exit with this status.
type StatusError int

func (s StatusError) Error() string { return fmt.Sprintf("exit status %d", int(s)) }

// Fail reports err on stderr under prefix, sends it to error reporting and
// returns StatusError(Failed).
func Fail(prefix string, err error) error {
	errorreport.Capture(err, prefix, "cli")
	fmt.Fprintf(os.Stderr, "%s: %v\n", prefix, err)
	return StatusError(Failed)
}

// Misuse reports on stderr under prefix that the command was given what it
// cannot work with, and returns StatusError(Usage).
func Misuse(prefix, format string, a ...any) error {
	fmt.Fprintf(os.Stderr, "%s: %s\n", prefix, fmt.Sprintf(format, a...))
	return StatusError(Usage)
}

// Code is the exit status a command's error stands for: 0 for none, the
// StatusError it carries, or Failed.
func Code(err error) int {
	if err == nil {
		return 0
	}
	if s, ok := errors.AsType[StatusError](err); ok {
		return int(s)
	}
	return Failed
}

// InterruptContext returns a copy of ctx that ends at the first interrupt or
// SIGTERM. The signals then do what they did before, so a second interrupt
// ends a process that is slow to stop.
func InterruptContext(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	context.AfterFunc(ctx, stop)
	return ctx, stop
}
