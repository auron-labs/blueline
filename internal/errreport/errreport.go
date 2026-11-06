// Package errreport sends Go process errors and panics to Sentry. It is
// inert unless SENTRY_DSN is set; SENTRY_ENVIRONMENT and SENTRY_RELEASE are
// read by the SDK itself.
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

var logTimestamp = regexp.MustCompile(`^\d{4}/\d\d/\d\d \d\d:\d\d:\d\d(\.\d+)? `)

// Init starts reporting when SENTRY_DSN is set and returns the function that
// flushes pending events; call it before the process exits. Messages written
// through the standard log package are reported as errors.
func Init() (flush func()) {
	dsn := os.Getenv("SENTRY_DSN")
	if dsn == "" {
		return func() {}
	}
	err := sentry.Init(sentry.ClientOptions{
		Dsn:              dsn,
		AttachStacktrace: true,
		SendDefaultPII:   false,
		// The SDK would otherwise report the machine's hostname.
		ServerName: "penpoc",
		BeforeSend: scrubHome,
	})
	if err != nil {
		log.Printf("sentry disabled: %v", err)
		return func() {}
	}
	log.SetOutput(logWriter{os.Stderr})
	return func() { sentry.Flush(flushTimeout) }
}

// Capture reports err. It does nothing when reporting is not enabled.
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

// logWriter reports each log line as an error event and passes it on.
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
