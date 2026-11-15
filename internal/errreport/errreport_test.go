package errreport

import (
	"compress/gzip"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/getsentry/sentry-go"
)

// collector is a local Sentry endpoint that records envelope bodies.
type collector struct {
	*httptest.Server
	mu     sync.Mutex
	bodies []string
}

func newCollector(t *testing.T) *collector {
	t.Helper()
	c := &collector{}
	c.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body io.Reader = r.Body
		if r.Header.Get("Content-Encoding") == "gzip" {
			zr, err := gzip.NewReader(r.Body)
			if err != nil {
				t.Errorf("gzip: %v", err)
				return
			}
			body = zr
		}
		data, _ := io.ReadAll(body)
		c.mu.Lock()
		c.bodies = append(c.bodies, string(data))
		c.mu.Unlock()
	}))
	t.Cleanup(c.Close)
	return c
}

func (c *collector) received() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.bodies...)
}

func (c *collector) dsn() string {
	return "http://public@" + strings.TrimPrefix(c.URL, "http://") + "/1"
}

func initWithDSN(t *testing.T, value string) (flush func()) {
	t.Helper()
	previous := dsn
	dsn = value
	flush = Init()
	t.Cleanup(func() {
		dsn = previous
		sentry.CurrentHub().BindClient(nil)
		log.SetOutput(os.Stderr)
	})
	return flush
}

func TestInitWithoutDSNSendsNothing(t *testing.T) {
	c := newCollector(t)
	flush := initWithDSN(t, "")
	if sentry.CurrentHub().Client().IsEnabled() {
		t.Fatal("client enabled without a DSN")
	}
	Capture(errors.New("never sent"))
	func() {
		defer func() { _ = recover() }()
		defer Recover()
		panic("never sent")
	}()
	flush()
	if got := c.received(); len(got) != 0 {
		t.Fatalf("received %d envelopes without a DSN", len(got))
	}
}

func TestCaptureAndLoggedErrorsAreReported(t *testing.T) {
	c := newCollector(t)
	flush := initWithDSN(t, c.dsn())
	log.SetOutput(logWriter{io.Discard})

	Capture(errors.New("export exploded"))
	log.Printf("history: record %s: %v", "/tmp/a.mqt", errors.New("disk full"))
	flush()

	joined := strings.Join(c.received(), "\n")
	for _, want := range []string{"export exploded", "history: record /tmp/a.mqt: disk full"} {
		if !strings.Contains(joined, want) {
			t.Errorf("no envelope mentions %q:\n%s", want, joined)
		}
	}
}

func TestRecoverReportsPanicAndRepanics(t *testing.T) {
	c := newCollector(t)
	initWithDSN(t, c.dsn())

	var repanicked any
	func() {
		defer func() { repanicked = recover() }()
		defer Recover()
		panic("tool socket blew up")
	}()

	if repanicked != "tool socket blew up" {
		t.Fatalf("panic was not re-raised: %v", repanicked)
	}
	if joined := strings.Join(c.received(), "\n"); !strings.Contains(joined, "tool socket blew up") {
		t.Fatalf("panic not reported:\n%s", joined)
	}
}

func TestEventsDoNotCarryTheHomeDirectory(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("no home directory")
	}
	event := scrubHome(&sentry.Event{Message: "open " + home + "/x.mqt"}, nil)
	if strings.Contains(event.Message, home) {
		t.Fatalf("home directory left in %q", event.Message)
	}
}
