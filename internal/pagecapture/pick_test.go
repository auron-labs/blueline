package pagecapture

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// pickPage answers the picker's install, then settles the pick with settle.
type pickPage struct {
	settle  func(ctx context.Context) (any, error)
	scripts []string
}

func (p *pickPage) EvalContext(ctx context.Context, code string) (any, error) {
	p.scripts = append(p.scripts, code)
	if strings.HasSuffix(code, ".settled") {
		return p.settle(ctx)
	}
	return true, nil
}

func TestPickReportsHowThePickEnded(t *testing.T) {
	for _, tc := range []struct {
		name   string
		settle func(ctx context.Context) (any, error)
		picked bool
		err    error
	}{
		{"picked", func(context.Context) (any, error) { return "picked", nil }, true, nil},
		{"escape", func(context.Context) (any, error) { return "cancelled", nil }, false, nil},
		{"navigated", func(context.Context) (any, error) { return nil, errors.New("page navigated") }, false, ErrPageChanged},
	} {
		page := &pickPage{settle: tc.settle}
		picked, err := Pick(context.Background(), page, "t")
		if picked != tc.picked || !errors.Is(err, tc.err) {
			t.Errorf("%s: Pick = %v, %v; want %v, %v", tc.name, picked, err, tc.picked, tc.err)
		}
	}
}

func TestPickCancelledByTheAppForgetsThePicker(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	page := &pickPage{settle: func(ctx context.Context) (any, error) {
		cancel()
		return nil, ctx.Err()
	}}
	picked, err := Pick(ctx, page, "t")
	if picked || err != nil {
		t.Fatalf("Pick = %v, %v; want a quiet cancel", picked, err)
	}
	if last := page.scripts[len(page.scripts)-1]; !strings.Contains(last, ".cancel()") {
		t.Fatalf("the picker was left in the page: %s", last)
	}
}
