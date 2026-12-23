// Package perf reports slow frames to Sentry: each one as a transaction of
// its phases and, now and then, with the CPU profile of the seconds around it,
// so a stall seen in use shows which functions it spent its time in.
package perf

import (
	"bytes"
	"context"
	"runtime/pprof"
	"sync"
	"time"

	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/ui"
	"github.com/getsentry/sentry-go"
)

const (
	// slowFrame is three refreshes at 60 Hz: a stutter a person notices.
	slowFrame = 50 * time.Millisecond
	// window is how long each rolling CPU profile runs.
	window = 10 * time.Second
	// profileEvery limits how often a profile is sent; a stall that repeats
	// would otherwise send one every window.
	profileEvery = 5 * time.Minute
)

var (
	mu      sync.Mutex
	slowest *ui.FrameTiming // the slowest frame since the current window began
)

// Start profiles the process's CPU in rolling windows and reports frames
// slower than slowFrame. It does nothing while error reporting is off.
// Profiling costs a few percent of CPU for as long as the app runs.
func Start() {
	if errorreport.DSN() == "" {
		return
	}
	ui.OnSlowFrame(slowFrame, func(f ui.FrameTiming) {
		go traceFrame(f)
		mu.Lock()
		if slowest == nil || f.Total > slowest.Total {
			slowest = &f
		}
		mu.Unlock()
	})
	go profile()
}

// traceFrame sends f as a transaction with a span for each phase. The phases
// are laid end to end from the frame's start; whatever the frame did outside
// them is the gap left at the end.
func traceFrame(f ui.FrameTiming) {
	tx := sentry.StartTransaction(context.Background(), "frame",
		sentry.WithOpName("ui.frame"), sentry.WithTransactionSource(sentry.SourceTask))
	tx.StartTime = f.Start
	tx.SetTag("frame.path", f.Path)
	at := f.Start
	for _, p := range []struct {
		op string
		d  time.Duration
	}{{"ui.animate", f.Animate}, {"ui.layout", f.Layout}, {"ui.paint", f.Paint}, {"ui.present", f.Present}} {
		s := tx.StartChild(p.op)
		s.StartTime, s.EndTime = at, at.Add(p.d)
		s.Finish()
		at = s.EndTime
	}
	tx.EndTime = f.Start.Add(f.Total)
	tx.Finish()
}

// profile runs back-to-back CPU profiles and, after a window with a slow
// frame, sends its profile, and the window before when the frame began there.
func profile() {
	var prev []byte
	var prevStart, lastSent time.Time
	for {
		var buf bytes.Buffer
		start := time.Now()
		if err := pprof.StartCPUProfile(&buf); err != nil {
			// Another profile is running, such as one taken through the
			// development build's pprof endpoint.
			prev = nil
			time.Sleep(window)
			continue
		}
		time.Sleep(window)
		pprof.StopCPUProfile()

		mu.Lock()
		f := slowest
		slowest = nil
		mu.Unlock()
		if f != nil && time.Since(lastSent) >= profileEvery && errorreport.DSN() != "" {
			before := prev
			if !f.Start.Before(start) || f.Start.Before(prevStart) {
				before = nil
			}
			sendProfile(*f, before, buf.Bytes())
			lastSent = time.Now()
		}
		prev, prevStart = buf.Bytes(), start
	}
}

func sendProfile(f ui.FrameTiming, before, during []byte) {
	ms := func(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
	sentry.WithScope(func(scope *sentry.Scope) {
		scope.SetTag("component", "ui")
		scope.SetTag("frame.path", f.Path)
		scope.SetContext("frame", sentry.Context{
			"total_ms": ms(f.Total), "animate_ms": ms(f.Animate), "layout_ms": ms(f.Layout),
			"paint_ms": ms(f.Paint), "present_ms": ms(f.Present),
		})
		scope.AddAttachment(&sentry.Attachment{Filename: "cpu.pprof", ContentType: "application/octet-stream", Payload: during})
		if before != nil {
			scope.AddAttachment(&sentry.Attachment{Filename: "cpu-before.pprof", ContentType: "application/octet-stream", Payload: before})
		}
		sentry.CaptureEvent(&sentry.Event{Level: sentry.LevelWarning, Message: "Slow frame"})
	})
}
