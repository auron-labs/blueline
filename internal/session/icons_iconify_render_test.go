package session

import (
	"blueline/internal/ble"
	"blueline/internal/icons"
	"image/color"
	"strings"
	"testing"
)

func renderIconifyPixel(t *testing.T, name, svg, fill string, x, y int) color.RGBA {
	t.Helper()
	if err := icons.StoreIconifySVG(name, []byte(svg)); err != nil {
		t.Fatal(err)
	}
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[{"id":"page","type":"frame","layout":"none","width":40,"height":40,"fill":"#FFFFFF","children":[{"id":"icon","type":"icon","x":8,"y":8,"width":24,"height":24,"library":"iconify","icon":"`+name+`","fill":"`+fill+`"}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return New(doc).renderRegion(ble.Rect{W: 40, H: 40}, 1).RGBAAt(x, y)
}

const (
	fullMonoIconifySVG    = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="currentColor" d="M0 0h24v24H0z"/></svg>`
	fullPaletteIconifySVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="#00FF00" d="M0 0h24v24H0z"/></svg>`
)

func TestMonotoneIconifyFollowsFill(t *testing.T) {
	got := renderIconifyPixel(t, "mdi:render-mono", fullMonoIconifySVG, "#FF0000", 20, 20)
	if got.R < 240 || got.G > 20 || got.B > 20 {
		t.Errorf("center pixel = %#v, want the node fill", got)
	}
}

func TestPaletteIconifyKeepsArtworkColors(t *testing.T) {
	got := renderIconifyPixel(t, "mdi:render-palette", fullPaletteIconifySVG, "#FF0000", 20, 20)
	if got.R > 20 || got.G < 240 || got.B > 20 {
		t.Errorf("center pixel = %#v, want the artwork palette", got)
	}
}

func TestPaletteIconifyFollowsNodeOpacity(t *testing.T) {
	const name = "mdi:render-opacity"
	if err := icons.StoreIconifySVG(name, []byte(fullPaletteIconifySVG)); err != nil {
		t.Fatal(err)
	}
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[{"id":"page","type":"frame","layout":"none","width":40,"height":40,"fill":"#FFFFFF","children":[{"id":"icon","type":"icon","x":8,"y":8,"width":24,"height":24,"library":"iconify","icon":"`+name+`","opacity":0.5}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	got := New(doc).renderRegion(ble.Rect{W: 40, H: 40}, 1).RGBAAt(20, 20)
	if got.R < 100 || got.R > 160 || got.G < 240 {
		t.Errorf("half-opacity green over white = %#v", got)
	}
}

func TestMixedPaletteIconifyBindsCurrentColorToFill(t *testing.T) {
	const mixed = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><rect x="0" y="0" width="12" height="24" fill="#00FF00"/><rect x="12" y="0" width="12" height="24" fill="currentColor"/></svg>`
	left := renderIconifyPixel(t, "mdi:render-mixed", mixed, "#FF0000", 10, 20)
	if left.R > 20 || left.G < 240 || left.B > 20 {
		t.Errorf("fixed-colour pixel = %#v, want the artwork green", left)
	}
	right := renderIconifyPixel(t, "mdi:render-mixed", mixed, "#FF0000", 30, 20)
	if right.R < 240 || right.G > 20 || right.B > 20 {
		t.Errorf("currentColor pixel = %#v, want the node fill", right)
	}
}

func TestPaletteIconifyKeepsAspectRatio(t *testing.T) {
	const wide = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 48 24"><rect width="48" height="24" fill="#00FF00"/></svg>`
	top := renderIconifyPixel(t, "mdi:render-wide", wide, "#FF0000", 20, 9)
	if top.R < 240 || top.G < 240 || top.B < 240 {
		t.Errorf("letterboxed pixel = %#v, want the white page", top)
	}
	center := renderIconifyPixel(t, "mdi:render-wide", wide, "#FF0000", 20, 20)
	if center.R > 20 || center.G < 240 || center.B > 20 {
		t.Errorf("center pixel = %#v, want the artwork palette", center)
	}
}
