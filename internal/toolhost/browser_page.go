package toolhost

// browser_page.go: what the browser tool needs of the browser pane's page.

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"maquette/internal/session"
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

// CaptureDOM reads the element rootExpr evaluates to in the page, or the
// whole page, and gathers its images. It blocks, so callers keep it off the
// UI thread.
func CaptureDOM(page PageScripts, rootExpr string, isPage bool) (*session.DOMCapture, error) {
	ctx, cancel := context.WithTimeout(context.Background(), domCaptureTimeout)
	defer cancel()
	raw, err := page.EvalContext(ctx, fmt.Sprintf("(%s)(%s, %t)", domCaptureJS, rootExpr, isPage))
	if err != nil {
		return nil, fmt.Errorf("page capture: %w", err)
	}
	text, ok := raw.(string)
	if !ok {
		return nil, errors.New("page capture: the page returned nothing")
	}
	return session.PrepareDOMCapture([]byte(text))
}
