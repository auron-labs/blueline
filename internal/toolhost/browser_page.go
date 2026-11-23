package toolhost

// browser_page.go: what the browser tool needs of the browser pane's page.

import (
	"blueline/internal/session"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

//go:embed dom_capture.js
var domCaptureJS string

const domCaptureTimeout = 30 * time.Second

// ShotScope is what a page screenshot covers.
type ShotScope int

// The scopes a page screenshot can cover.
const (
	ShotVisible ShotScope = iota // what the view shows now
	ShotPage                     // the whole page, scrolled through
	ShotElement                  // one element, scrolled through
)

// PageShot is a page screenshot. Width and Height are its size in CSS pixels,
// and URL is the address of the page it shows.
type PageShot struct {
	PNG           []byte
	Width, Height float64
	URL           string
}

// PageScripts runs JavaScript in the browser pane's page.
type PageScripts interface {
	EvalContext(ctx context.Context, code string) (any, error)
}

// DefaultKeepRepeats is how many items of each long repeated list a capture
// keeps when the caller does not choose.
const DefaultKeepRepeats = 20

// Repeat is a long list of same-shaped elements in a page, such as the rows
// of a log table or a feed's items. Name is the list's element and its first
// item's, and Height how tall the whole list is in CSS pixels.
type Repeat struct {
	Name   string  `json:"name"`
	Count  int     `json:"count"`
	Height float64 `json:"height"`
}

// FindRepeats lists the long repeated lists in the element rootExpr
// evaluates to, leaving out lists inside another list's items. It blocks, so
// callers keep it off the UI thread.
func FindRepeats(page PageScripts, rootExpr string) ([]Repeat, error) {
	ctx, cancel := context.WithTimeout(context.Background(), domCaptureTimeout)
	defer cancel()
	start := time.Now()
	raw, err := page.EvalContext(ctx, fmt.Sprintf("(%s)(%s, false, 0, true)", domCaptureJS, rootExpr))
	if err != nil {
		return nil, fmt.Errorf("page capture: %w", err)
	}
	text, _ := raw.(string)
	var found struct {
		Repeats []Repeat           `json:"repeats"`
		Timing  map[string]float64 `json:"timing"`
	}
	if err := json.Unmarshal([]byte(text), &found); err != nil {
		return nil, fmt.Errorf("page capture: repeated lists: %w", err)
	}
	LogPerf("find repeats %dms (in page %.0fms), %d lists", time.Since(start).Milliseconds(), found.Timing["find"], len(found.Repeats))
	return found.Repeats, nil
}

// CaptureDOM reads the element rootExpr evaluates to in the page, or the
// whole page, and gathers its images. keep is how many items of each long
// repeated list to capture, 0 for all of them. It blocks, so callers keep it
// off the UI thread.
func CaptureDOM(page PageScripts, rootExpr string, isPage bool, keep int) (*session.DOMCapture, error) {
	ctx, cancel := context.WithTimeout(context.Background(), domCaptureTimeout)
	defer cancel()
	start := time.Now()
	raw, err := page.EvalContext(ctx, fmt.Sprintf("(%s)(%s, %t, %d, false)", domCaptureJS, rootExpr, isPage, keep))
	if err != nil {
		return nil, fmt.Errorf("page capture: %w", err)
	}
	result, _ := raw.(map[string]any)
	text, ok := result["json"].(string)
	if !ok {
		return nil, errors.New("page capture: the page returned nothing")
	}
	evaluated := time.Since(start)
	capture, err := session.PrepareDOMCapture([]byte(text))
	if err != nil {
		return nil, err
	}
	if perfSink != nil {
		timing, _ := result["timing"].(map[string]any)
		var steps []string
		for _, step := range []string{"trim", "expand", "walk", "images", "json"} {
			if v, ok := timing[step].(float64); ok {
				steps = append(steps, fmt.Sprintf("%s %.0fms", step, v))
			}
		}
		nodes, _ := result["nodes"].(float64)
		LogPerf("capture %dms (in page: %s), %.1f MB, %d nodes, %d repeated items left out; prepare %dms",
			evaluated.Milliseconds(), strings.Join(steps, ", "), float64(len(text))/(1<<20), int(nodes), capture.Trimmed, (time.Since(start) - evaluated).Milliseconds())
	}
	return capture, nil
}

// perfSink receives LogPerf's lines; nil discards them.
var perfSink func(line string)

// SetPerfSink sends LogPerf's lines to sink. The profiling build sets one so
// that `mise run perf` keeps them in frames.log beside the frame stats. Call
// it before any capture runs.
func SetPerfSink(sink func(line string)) { perfSink = sink }

// LogPerf records how long part of bringing a page into a design took.
func LogPerf(format string, args ...any) {
	if perfSink != nil {
		perfSink(fmt.Sprintf(format, args...))
	}
}
