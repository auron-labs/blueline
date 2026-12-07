//go:build e2e

// Development build for live testing (`go build -tags e2e`): MyGo's
// automation socket listens when MYGO_AUTOMATION names a path, Go's pprof
// endpoints serve on BLUELINE_PPROF (a loopback host:port) when set, and
// BLUELINE_HANG_DIR names a folder that receives diagnostics whenever the UI
// freezes. Page captures report how long each step took on stderr.
package main

import (
	"blueline/internal/toolhost"
	"context"
	"fmt"
	"log"
	"net/http"
	_ "net/http/pprof"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"strconv"
	"time"

	"github.com/auron-labs/mygo"
	_ "github.com/auron-labs/mygo/plugins/automation"
)

func init() {
	if addr := os.Getenv("BLUELINE_PPROF"); addr != "" {
		go func() { log.Printf("pprof: %v", http.ListenAndServe(addr, nil)) }()
	}
	if dir := os.Getenv("BLUELINE_HANG_DIR"); dir != "" {
		mygo.App.WhenReady(func() { go watchMainThread(dir) })
	}
	toolhost.SetPerfSink(func(line string) { logStderr("capture: " + line) })
}

// macOS shows the spinning cursor once the main thread has left events
// unanswered for about this long.
const hangAfter = 2 * time.Second

// watchMainThread pings the main thread and, when a ping goes unanswered for
// hangAfter, captures the hang once and reports on stderr how long it lasted.
func watchMainThread(dir string) {
	for {
		time.Sleep(500 * time.Millisecond)
		answered := make(chan struct{})
		go func() {
			// Returns without running the function once the app has quit.
			mygo.RunOnMain(func() {})
			close(answered)
		}()
		select {
		case <-answered:
			continue
		case <-time.After(hangAfter):
		}
		start := time.Now().Add(-hangAfter)
		logHangf("main thread unresponsive since %s; %s", start.Format("15:04:05"), captureHang(dir, start.Format("150405")))
		<-answered
		logHangf("main thread answered after %s", time.Since(start).Round(100*time.Millisecond))
	}
}

func logHangf(format string, args ...any) { logStderr("hang: " + fmt.Sprintf(format, args...)) }

// logStderr writes line to stderr, which `mise run perf` keeps in frames.log,
// in the standard log's clock format so the line sits among the frame stats.
// The standard log goes to a file and to error reporting instead.
func logStderr(line string) {
	fmt.Fprintf(os.Stderr, "%s %s\n", time.Now().Format("2006/01/02 15:04:05"), line)
}

// captureHang writes every goroutine's stack and, on macOS, a `sample` of
// every native thread: a main thread stuck in AppKit or Metal looks idle in
// a goroutine dump, so only the sample shows where it is.
func captureHang(dir, stamp string) string {
	goroutines := filepath.Join(dir, "hang-"+stamp+"-goroutines.txt")
	if err := writeGoroutines(goroutines); err != nil {
		return err.Error()
	}
	if runtime.GOOS != "darwin" {
		return "wrote " + goroutines
	}
	sample := filepath.Join(dir, "hang-"+stamp+"-sample.txt")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sample", strconv.Itoa(os.Getpid()), "3", "-file", sample) //nolint:gosec // our own pid and output folder
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Sprintf("wrote %s; sample: %v: %s", goroutines, err, out)
	}
	return fmt.Sprintf("wrote %s and %s", goroutines, sample)
}

func writeGoroutines(path string) error {
	f, err := os.Create(path) //nolint:gosec // the folder BLUELINE_HANG_DIR names
	if err != nil {
		return fmt.Errorf("goroutine dump: %w", err)
	}
	err = pprof.Lookup("goroutine").WriteTo(f, 2)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("goroutine dump: %w", err)
	}
	return nil
}
