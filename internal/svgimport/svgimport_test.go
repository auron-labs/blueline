package svgimport

import (
	"blueline/internal/ble"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func imported(t *testing.T, markup string) (*ble.Document, Result) {
	t.Helper()
	d := ble.NewDocument()
	res, err := Import([]byte(markup), "logo.svg", d.IDAllocator())
	if err != nil {
		t.Fatal(err)
	}
	d.AddChild(nil, res.Root)
	if err := d.Validate(); err != nil {
		t.Fatalf("invalid after import: %v", err)
	}
	return d, res
}

func named(t *testing.T, d *ble.Document, name string) *ble.Node {
	t.Helper()
	var found *ble.Node
	d.Children[0].Each(func(n *ble.Node) bool {
		if n.Str("name") == name {
			found = n
		}
		return found == nil
	})
	if found == nil {
		t.Fatalf("no layer named %q", name)
	}
	return found
}

func wantBox(t *testing.T, n *ble.Node, x, y, w, h float64) {
	t.Helper()
	got := [4]float64{n.NumOr("x", 0), n.NumOr("y", 0), n.NumOr("width", 0), n.NumOr("height", 0)}
	if got != [4]float64{x, y, w, h} {
		t.Errorf("%s box = %v, want %v", n.Str("name"), got, [4]float64{x, y, w, h})
	}
}

func TestImportPlacesShapesThroughViewBoxAndTransforms(t *testing.T) {
	d, _ := imported(t, `<svg viewBox="0 0 50 50" width="100" height="100">
 <g id="mark" transform="translate(10 10) scale(2)">
  <rect id="square" width="5" height="5" rx="1"/>
  <path id="ring" fill-rule="evenodd" d="M0 10H10V20H0Z M2 12H8V18H2Z"/>
 </g>
 <rect id="turned" x="20" y="0" width="10" height="10" transform="rotate(90 25 5)" style="fill:#0f0"/>
</svg>`)
	wantBox(t, d.Children[0], 0, 0, 100, 100)
	mark := named(t, d, "mark")
	if mark.Type != "group" {
		t.Fatalf("mark is a %s", mark.Type)
	}
	wantBox(t, mark, 20, 20, 40, 80)
	square := named(t, d, "square")
	wantBox(t, square, 0, 0, 20, 20)
	if square.Type != "rectangle" || square.NumOr("cornerRadius", 0) != 4 || square.Str("fill") != "#000000" {
		t.Errorf("square = %s radius %v fill %v", square.Type, square.Value("cornerRadius"), square.Value("fill"))
	}
	ring := named(t, d, "ring")
	wantBox(t, ring, 0, 40, 40, 40)
	if ring.Str("fillRule") != "evenodd" || !strings.HasPrefix(ring.Str("geometry"), "M0 0L40 0") {
		t.Errorf("ring rule %q geometry %q", ring.Str("fillRule"), ring.Str("geometry"))
	}
	turned := named(t, d, "turned")
	wantBox(t, turned, 40, 0, 20, 20)
	if turned.Type != "path" || turned.Str("fill") != "#00FF00" {
		t.Errorf("turned = %s %v", turned.Type, turned.Value("fill"))
	}
}

func TestImportCascadesStylesAndFitsGradients(t *testing.T) {
	d, _ := imported(t, `<svg viewBox="0 0 200 100">
 <style>.brand { fill: rebeccapurple } #own { fill: url(#fade) }</style>
 <defs>
  <linearGradient id="stops"><stop offset="0" stop-color="red"/><stop offset="100%" style="stop-color:#00f;stop-opacity:.5"/></linearGradient>
  <linearGradient id="fade" href="#stops" x1="0" y1="0" x2="0" y2="1"/>
  <radialGradient id="glow" href="#stops" gradientUnits="userSpaceOnUse" cx="150" cy="50" r="20" gradientTransform="translate(150 50) scale(2 1) translate(-150 -50)"/>
  <symbol id="dot" viewBox="0 0 2 2"><circle cx="1" cy="1" r="1"/></symbol>
 </defs>
 <g color="#123456" stroke-linecap="round">
  <rect id="classed" class="brand" fill="red" width="10" height="10"/>
  <rect id="current" fill="currentColor" fill-opacity="0.5" x="10" width="10" height="10"/>
  <line id="stroke" x1="0" y1="20" x2="40" y2="20" stroke="currentColor" stroke-width="3"/>
 </g>
 <rect id="own" y="40" width="40" height="20"/>
 <rect id="lit" x="100" width="100" height="100" fill="url(#glow)"/>
 <use id="used" href="#dot" x="60" y="10" width="20" height="20"/>
</svg>`)
	for name, want := range map[string]string{"classed": "#663399", "current": "#12345680"} {
		if got := named(t, d, name).Str("fill"); got != want {
			t.Errorf("%s fill = %q, want %q", name, got, want)
		}
	}
	stroke := named(t, d, "stroke")
	if stroke.Str("stroke") != "#123456" || stroke.NumOr("strokeWidth", 0) != 3 || stroke.Str("strokeLinecap") != "round" || stroke.Has("fill") {
		t.Errorf("stroke = %v %v %v fill %v", stroke.Value("stroke"), stroke.Value("strokeWidth"), stroke.Value("strokeLinecap"), stroke.Value("fill"))
	}
	fade := ble.ReadGradient(named(t, d, "own").Value("fill").(map[string]any))
	if start, end := fade.LinearLine(40, 20); ble.RoundTo(start.Y, 2) != 0 || ble.RoundTo(end.Y, 2) != 20 || ble.RoundTo(start.X, 2) != ble.RoundTo(end.X, 2) {
		t.Errorf("gradient runs %v to %v, want top to bottom", start, end)
	}
	glow := ble.ReadGradient(named(t, d, "lit").Value("fill").(map[string]any))
	if rx, ry := glow.Radii(100, 100); glow.Type != "radial" || ble.RoundTo(rx, 2) != 40 || ble.RoundTo(ry, 2) != 20 || glow.CenterX != 0.5 {
		t.Errorf("radial = %+v", glow)
	}
	wantBox(t, named(t, d, "used").Children()[0], 0, 0, 20, 20)
}

func TestImportListsWhatItLeavesOut(t *testing.T) {
	d, res := imported(t, `<svg width="40" height="40">
 <defs><clipPath id="half"><rect width="20" height="40"/></clipPath><mask id="m"/></defs>
 <rect id="kept" width="40" height="40" mask="url(#m)" onclick="x()"/>
 <rect id="clipped" width="40" height="40" clip-path="url(#half)"/>
 <script>alert(1)</script>
 <image href="https://example.com/a.png"/>
 <use href="other.svg#x"/>
 <g id="loop"><use href="#loop"/></g>
 <animate attributeName="x"/>
</svg>`)
	for _, want := range []string{"mask", "script", "image element", "external reference", "recursive <use>", "animation"} {
		if !slices.Contains(res.Unsupported, want) {
			t.Errorf("%q not listed in %q", want, res.Unsupported)
		}
	}
	frame := named(t, d, "clipped")
	wantBox(t, frame, 0, 0, 20, 40)
	if frame.Type != "frame" || frame.Value("clip") != true {
		t.Errorf("clipped = %s", frame.Type)
	}
}

func TestImportRefusesOversizedAndExplodingMarkup(t *testing.T) {
	// Each level uses the one before ten times over.
	var bomb strings.Builder
	bomb.WriteString(`<svg width="10" height="10"><defs><rect id="l0" width="1" height="1"/>`)
	for i := 1; i <= 7; i++ {
		fmt.Fprintf(&bomb, `<g id="l%d">%s</g>`, i, strings.Repeat(fmt.Sprintf(`<use href="#l%d"/>`, i-1), 10))
	}
	bomb.WriteString(`</defs><use href="#l7"/></svg>`)
	for name, markup := range map[string]string{
		"use expansion": bomb.String(),
		"deep nesting":  "<svg>" + strings.Repeat("<g>", maxDepth+1) + strings.Repeat("</g>", maxDepth+1) + "</svg>",
		"large file":    "<svg>" + strings.Repeat(" ", MaxBytes) + "</svg>",
		"entities":      `<!DOCTYPE svg [<!ENTITY a "aaaa">]><svg><text>&a;</text></svg>`,
	} {
		if _, err := Import([]byte(markup), name, ble.NewDocument().IDAllocator()); err == nil {
			t.Errorf("%s was imported", name)
		}
	}
}

func TestImportRefusesTextMultipliedByUse(t *testing.T) {
	markup := `<svg viewBox="0 0 10 10"><defs><text id="t">` + strings.Repeat(`<tspan>a</tspan>`, 5000) +
		`</text></defs>` + strings.Repeat(`<use href="#t"/>`, 5000) + `</svg>`
	_, err := Import([]byte(markup), "big.svg", ble.NewDocument().IDAllocator())
	if err == nil {
		t.Fatal("imported")
	}
}

func TestImportResolvesPercentagesWithoutASize(t *testing.T) {
	d, _ := imported(t, `<svg><rect id="all" width="100%" height="50%"/></svg>`)
	wantBox(t, named(t, d, "all"), 0, 0, 300, 75)
}

func TestImportKeepsAShapedClipAsAMask(t *testing.T) {
	d, res := imported(t, `<svg viewBox="0 0 40 40">
 <defs><clipPath id="head"><ellipse cx="20" cy="20" rx="15" ry="10"/></clipPath>
  <clipPath id="two"><circle r="4"/><circle r="8"/></clipPath></defs>
 <g id="face" clip-path="url(#head)" opacity="0.5"><rect id="patch" width="40" height="20" fill="#f80"/></g>
 <rect id="whole" width="4" height="4" clip-path="url(#two)"/>
</svg>`)
	face := named(t, d, "face")
	if face.Type != "group" || len(face.Children()) != 2 || face.NumOr("opacity", 1) != 0.5 {
		t.Fatalf("face = %s with %d layers", face.Type, len(face.Children()))
	}
	wantBox(t, face, 5, 10, 30, 20)
	mask := face.Children()[0]
	if !mask.BoolOr("mask", false) || mask.Has("fill") || mask.Type != "path" {
		t.Errorf("mask = %s fill %v", mask.Type, mask.Value("fill"))
	}
	wantBox(t, mask, 0, 0, 30, 20)
	wantBox(t, named(t, d, "patch"), -5, -10, 40, 20)
	if !slices.Equal(res.Unsupported, []string{"clip path that is not one shape"}) {
		t.Errorf("unsupported = %q", res.Unsupported)
	}
}
