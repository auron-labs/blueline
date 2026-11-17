// Package errreport sends Go process errors and panics to Sentry. It is
// inert unless a DSN was linked into the binary at build time (see dsn);
// SENTRY_ENVIRONMENT and SENTRY_RELEASE are read by the SDK itself.
package errreport

import (
	"io"
	"log"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/getsentry/sentry-go"
)

const flushTimeout = 2 * time.Second

// dsn is set at build time with -ldflags "-X blueline/internal/errreport.dsn=$SENTRY_DSN".
// It is linked in, not read at run time, because the app and the MCP servers
// agents launch start in environments that do not carry the builder's variables.
var dsn string

var logTimestamp = regexp.MustCompile(`^\d{4}/\d\d/\d\d \d\d:\d\d:\d\d(\.\d+)? `)

// Init starts reporting when a DSN is linked in and returns the function that
// flushes pending events; call it before the process exits. Messages written
// through the standard log package are reported as errors.
func Init() (flush func()) {
	if dsn == "" {
		return func() {}
	}
	err := sentry.Init(sentry.ClientOptions{
		Dsn:              dsn,
		AttachStacktrace: true,
		SendDefaultPII:   false,
		// The SDK would otherwise report the machine's hostname.
		ServerName: "blueline",
		BeforeSend: scrubHome,
	})
	if err != nil {
		log.Printf("sentry disabled: %v", err)
		return func() {}
	}
	log.SetOutput(logWriter{os.Stderr})
	return func() { sentry.Flush(flushTimeout) }
}

// SetLogOutput sends the standard log package's output to w, still reporting
// it when Init linked in a DSN.
func SetLogOutput(w io.Writer) {
	if dsn == "" {
		log.SetOutput(w)
		return
	}
	log.SetOutput(logWriter{w})
}

func Capture(err error) {
	if err != nil {
		sentry.CaptureException(err)
	}
}

// Recover is deferred at the top of a goroutine (and of main). It reports a
// panic, flushes, and panics again so the crash behaves as it would without
// reporting.
func Recover() {
	if !sentry.CurrentHub().Client().IsEnabled() {
		return
	}
	if r := recover(); r != nil {
		sentry.CurrentHub().Recover(r)
		sentry.Flush(flushTimeout)
		panic(r)
	}
}

type logWriter struct{ out io.Writer }

func (w logWriter) Write(p []byte) (int, error) {
	msg := strings.TrimSpace(logTimestamp.ReplaceAllString(string(p), ""))
	if msg != "" {
		sentry.CurrentHub().WithScope(func(scope *sentry.Scope) {
			scope.SetLevel(sentry.LevelError)
			sentry.CaptureMessage(msg)
		})
	}
	return w.out.Write(p)
}

// scrubHome keeps the user's account name out of events, which would
// otherwise appear in file paths inside error text.
func scrubHome(event *sentry.Event, _ *sentry.EventHint) *sentry.Event {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return event
	}
	event.Message = strings.ReplaceAll(event.Message, home, "~")
	for i := range event.Exception {
		event.Exception[i].Value = strings.ReplaceAll(event.Exception[i].Value, home, "~")
	}
	return event
}
