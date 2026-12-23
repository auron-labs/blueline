package pagecapture

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
)

//go:embed dom_pick.js
var domPickJS string

// ErrPageChanged is Pick's error when the page went away before the person
// picked an element.
var ErrPageChanged = errors.New(contract.PageChanged)

// Pick lets the person pick an element of the page: it outlines the element
// under the pointer and waits until they click one (true), cancel with
// Escape, or the page changes. The picker is kept under token, and
// PickedElement(token) is then the picked element; Forget removes it. Ending
// ctx cancels the pick from the app's side.
func Pick(ctx context.Context, page Scripts, token string) (picked bool, err error) {
	if _, err := page.EvalContext(ctx, fmt.Sprintf("(%s)(%q)", domPickJS, token)); err != nil {
		return false, fmt.Errorf("could not start picking: %w", err)
	}
	state, err := page.EvalContext(ctx, fmt.Sprintf("window[%q].settled", token))
	if ctx.Err() != nil {
		Forget(context.WithoutCancel(ctx), page, token)
		return false, nil //nolint:nilerr // the app ended the pick, which is not a failure
	}
	if err != nil {
		return false, ErrPageChanged
	}
	return state == "picked", nil
}

// PickedElement is the script expression for the element picked under token.
func PickedElement(token string) string { return fmt.Sprintf("window[%q].el", token) }

// Forget ends the pick under token and removes it from the page.
func Forget(ctx context.Context, page Scripts, token string) {
	_, _ = page.EvalContext(ctx, fmt.Sprintf("if (window[%q]) { window[%q].cancel(); delete window[%q]; }", token, token, token))
}
