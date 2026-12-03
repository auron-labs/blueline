package editor

import (
	"blueline/internal/toolhost"
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strconv"
	"strings"
	"testing"
)

// scrollingPage is a page 100 wide and 250 tall, shown through a 100x100
// window at 2 image pixels per page pixel. Every page pixel's colour tells
// its row, so a joined capture shows whether the pieces were placed right.
type scrollingPage struct {
	y      float64
	scroll []float64
	hidden []bool
}

const shotPageHeight = 250

func (p *scrollingPage) EvalContext(_ context.Context, code string) (any, error) {
	args := strings.TrimPrefix(code, "("+pageShotJS+")(")
	switch {
	case strings.HasPrefix(args, "'restore'"):
		return "", nil
	case strings.HasPrefix(args, "'measure'"):
		return `{"iw":100,"ih":100,"vw":100,"vh":100,"region":{"x":0,"y":0,"w":100,"h":250}}`, nil
	}
	var x, y float64
	_ = x
	var hide bool
	if _, err := fmt.Sscanf(args, "'scroll', null, %g, %g, %t", &x, &y, &hide); err != nil {
		return nil, fmt.Errorf("parse scroll args: %w", err)
	}
	p.y = min(y, shotPageHeight-100)
	p.scroll = append(p.scroll, y)
	p.hidden = append(p.hidden, hide)
	return `[0,` + strconv.FormatFloat(p.y, 'f', -1, 64) + `]`, nil
}

func (p *scrollingPage) grab() ([]byte, error) {
	img := image.NewNRGBA(image.Rect(0, 0, 200, 200))
	for row := range 200 {
		docRow := int(p.y) + row/2
		for col := range 200 {
			img.Set(col, row, color.NRGBA{R: uint8(docRow), G: uint8(col / 2), A: 255}) //nolint:gosec // G115: test pixels wrap harmlessly
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("encode page shot: %w", err)
	}
	return buf.Bytes(), nil
}

func TestCapturePageJoinsPiecesOfATallPage(t *testing.T) {
	page := &scrollingPage{}
	shot, err := capturePage(context.Background(), page, page.grab, toolhost.ShotPage, "document.documentElement")
	if err != nil {
		t.Fatal(err)
	}
	if shot.Width != 100 || shot.Height != shotPageHeight {
		t.Fatalf("size %vx%v, want the whole page", shot.Width, shot.Height)
	}
	img, err := png.Decode(bytes.NewReader(shot.PNG))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 200 || b.Dy() != 500 {
		t.Fatalf("image %v, want 200x500", b)
	}
	for row := range 500 {
		want := uint8(row / 2)
		if got := color.NRGBAModel.Convert(img.At(37, row)).(color.NRGBA).R; got != want {
			t.Fatalf("image row %d shows page row %d, want %d", row, got, want)
		}
	}
	if len(page.scroll) != 3 || page.hidden[0] || !page.hidden[1] || !page.hidden[2] {
		t.Fatalf("scrolled to %v hiding %v; want three pieces, fixed elements hidden after the first", page.scroll, page.hidden)
	}
}

func TestCapturePageRefusesAMismatchedCapture(t *testing.T) {
	page := &scrollingPage{}
	grab := func() ([]byte, error) {
		var buf bytes.Buffer
		err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 200, 120)))
		return buf.Bytes(), err
	}
	if _, err := capturePage(context.Background(), page, grab, toolhost.ShotPage, "document.documentElement"); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("a capture with the wrong proportions returned %v", err)
	}
}
