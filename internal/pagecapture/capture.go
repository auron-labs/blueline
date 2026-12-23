// Package pagecapture reads a web page into Blueline: it captures an element
// or the whole page as DOM for import, lists its long repeated lists, lets the
// person pick an element, reads an element back for an agent, and
// photographs the page. The page is untrusted, so everything runs as script
// the app evaluates in the page; nothing in the page can call the app. The
// browser extension runs the same scripts in the user's own browser.
package pagecapture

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

var (
	//go:embed dom_capture.js
	domCaptureJS string
	//go:embed dom_read.js
	domReadJS string
	//go:embed contract.json
	contractJSON []byte
)

// contract holds the values the app and the browser extension share; the
// extension's build reads the same file.
var contract = func() (c struct {
	KeepRepeats   int    `json:"keepRepeats"`
	MaxImageBytes int    `json:"maxImageBytes"`
	PageChanged   string `json:"pageChanged"`
},
) {
	if err := json.Unmarshal(contractJSON, &c); err != nil {
		panic("pagecapture: contract.json: " + err.Error())
	}
	return c
}()

var (
	// DefaultKeepRepeats is how many items of each long repeated list a
	// capture keeps when the caller does not choose.
	DefaultKeepRepeats = contract.KeepRepeats
	// MaxImageBytes is the largest image a capture carries; larger ones are
	// left for the app to fetch.
	MaxImageBytes = contract.MaxImageBytes
)

const domCaptureTimeout = 30 * time.Second

// Scripts runs JavaScript in a page.
type Scripts interface {
	EvalContext(ctx context.Context, code string) (any, error)
}

// Page is a browser pane's page. Capture and Load wait for the page, so they
// are called off the UI thread.
type Page interface {
	Scripts
	Capture(ctx context.Context, scope ShotScope, rootExpr string) (Shot, error)
	// Load navigates to an address NormalizeURL accepted and returns when
	// the page has loaded, or fails with the reason it did not.
	Load(ctx context.Context, url string) error
}

// ScriptError is a script that threw in the page. A Page returns it from
// EvalContext so callers can report the page's own message.
type ScriptError struct{ Message string }

func (e *ScriptError) Error() string { return "page script: " + e.Message }

// Repeat is a long list of same-shaped elements in a page, such as the rows
// of a log table or a feed's items. Name is the list's element and its first
// item's, and Height how tall the whole list is in CSS pixels.
type Repeat struct {
	Name   string  `json:"name"`
	Count  int     `json:"count"`
	Height float64 `json:"height"`
}

func captureCall(rootExpr string, isPage bool, keep int, findOnly bool) string {
	return fmt.Sprintf("(%s)(%s, %t, %d, %t, %d)", domCaptureJS, rootExpr, isPage, keep, findOnly, MaxImageBytes)
}

// FindRepeats lists the long repeated lists in the element rootExpr
// evaluates to, leaving out lists inside another list's items. It blocks, so
// callers keep it off the UI thread.
func FindRepeats(page Scripts, rootExpr string) ([]Repeat, error) {
	ctx, cancel := context.WithTimeout(context.Background(), domCaptureTimeout)
	defer cancel()
	start := time.Now()
	raw, err := page.EvalContext(ctx, captureCall(rootExpr, false, 0, true))
	if err != nil {
		return nil, fmt.Errorf("page capture: %w", err)
	}
	text, ok := raw.(string)
	if !ok {
		return nil, errors.New("page capture: the page returned nothing")
	}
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
func CaptureDOM(page Scripts, rootExpr string, isPage bool, keep int) (*session.DOMCapture, error) {
	ctx, cancel := context.WithTimeout(context.Background(), domCaptureTimeout)
	defer cancel()
	start := time.Now()
	raw, err := page.EvalContext(ctx, captureCall(rootExpr, isPage, keep, false))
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

// ReadElement describes the element rootExpr evaluates to as JSON text for
// an agent: its tag, attributes, text, box and distinguishing styles, with
// its descendants.
func ReadElement(ctx context.Context, page Scripts, rootExpr string) (string, error) {
	raw, err := page.EvalContext(ctx, fmt.Sprintf("(%s)(%s)", domReadJS, rootExpr))
	if err != nil {
		return "", err
	}
	text, ok := raw.(string)
	if !ok {
		return "", errors.New("the page returned nothing")
	}
	return text, nil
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
