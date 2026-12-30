package markup

import (
	"blueline/internal/ble"
	"blueline/internal/fonts"
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func exportedSVG(t *testing.T, src Source) string {
	t.Helper()
	out, _ := SVG(src)
	data := string(out)
	dec := xml.NewDecoder(strings.NewReader(data))
	for {
		if _, err := dec.Token(); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatalf("svg is not well-formed: %v\n%s", err, data)
		}
	}
	return data
}

func TestSVGExportPaintsGradientsImagesAndIcons(t *testing.T) {
	src, _ := htmlSource(t)
	svg := exportedSVG(t, src)

	ref := regexp.MustCompile(`fill="url\(#(gradient\d+)\)"`).FindStringSubmatch(svg)
	if ref == nil {
		t.Fatalf("no shape fills with a gradient:\n%s", svg)
	}
	if !strings.Contains(svg, `<linearGradient id="`+ref[1]+`"`) {
		t.Errorf("gradient %s is referenced but not defined", ref[1])
	}
	if !strings.Contains(svg, `<image href="data:image/png;base64,`) {
		t.Error("the image fill is not embedded")
	}
	if tint := strings.Index(svg, `fill="rgba(0,0,0,0.502)"`); tint < 0 || strings.Index(svg, "<image") > tint {
		t.Error("the colour layer above the image is missing or below it")
	}
	if !strings.Contains(svg, `viewBox="0 0 24 24"`) || !strings.Contains(svg, `stroke-linecap="round"`) {
		t.Errorf("the icon's shapes are missing:\n%s", svg)
	}
}

func TestSVGExportSkipsDisabledPaints(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
 {"type":"rectangle","id":"a","x":0,"y":0,"width":40,"height":40,"fill":[{"type":"color","color":"#112233"},{"type":"color","color":"#AA0000","enabled":false}]},
 {"type":"rectangle","id":"b","x":50,"y":0,"width":40,"height":40,"fill":{"type":"color","color":"#00AA00","enabled":false}}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svg := exportedSVG(t, sourceOf(doc))
	if strings.Contains(svg, "AA0000") || strings.Contains(svg, "00AA00") {
		t.Errorf("a disabled paint was drawn:\n%s", svg)
	}
	if !strings.Contains(svg, `fill="#112233"`) {
		t.Errorf("the enabled paint is missing:\n%s", svg)
	}
}

func TestSVGExportHonoursPerCornerRadiiAndDefaultPolygon(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
 {"type":"rectangle","id":"a","x":0,"y":0,"width":40,"height":40,"cornerRadius":[8,0,0,0],"fill":"#112233"},
 {"type":"rectangle","id":"b","x":50,"y":0,"width":40,"height":40,"cornerRadius":[6,6,6,6],"fill":"#112233"},
 {"type":"polygon","id":"c","x":100,"y":0,"width":40,"height":40,"fill":"#112233"},
 {"type":"frame","id":"pill","x":0,"y":50,"width":80,"height":24,"cornerRadius":9999,"clip":true,"fill":"#112233","children":[
  {"type":"rectangle","id":"inner","x":0,"y":0,"width":10,"height":10,"fill":"#FFFFFF"}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svg := exportedSVG(t, sourceOf(doc))
	if !strings.Contains(svg, `<path d="M8 0`) {
		t.Errorf("the rectangle with different corners is not a rounded path:\n%s", svg)
	}
	if !strings.Contains(svg, `rx="6"`) {
		t.Errorf("equal corners should stay a rect with one radius:\n%s", svg)
	}
	// A radius past half the shorter side is a pill, in the box and its clip.
	if strings.Contains(svg, `rx="9999"`) || strings.Count(svg, `rx="12"`) < 2 {
		t.Errorf("an oversized radius is not held to a pill:\n%s", svg)
	}
	if got := strings.Count(regexp.MustCompile(`<polygon points="([^"]*)"`).FindStringSubmatch(svg)[1], " ") + 1; got != 3 {
		t.Errorf("polygon without a count has %d vertices, want 3", got)
	}
}

func TestSVGExportMapsAPathsViewBoxOntoItsBox(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
 {"type":"path","id":"p","x":0,"y":0,"width":100,"height":100,"geometry":"M5 5 L10 10","viewBox":[0,0,20,20],"fill":"#112233"}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if svg := exportedSVG(t, sourceOf(doc)); !strings.Contains(svg, `d="M25 25L50 50"`) {
		t.Errorf("the path is not placed by its view box:\n%s", svg)
	}
}

func TestSVGExportFollowsThePainter(t *testing.T) {
	if err := fonts.Register(); err != nil {
		t.Fatal(err)
	}
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
 {"type":"frame","id":"f","x":0,"y":0,"width":100,"height":100,"layout":"none","clip":true,"opacity":0.5,"children":[
  {"type":"rectangle","id":"r","x":10,"y":10,"width":20,"height":20,"rotation":90,"fill":"#112233","opacity":0.5},
  {"type":"path","id":"p","x":40,"y":10,"width":40,"height":40,"fillRule":"evenodd","geometry":"M0 0H40V40H0Z","stroke":"#000000","strokeLinecap":"round"},
  {"type":"text","id":"t","x":0,"y":60,"content":"Acme","fontFamily":"Inter","fontWeight":"800","fontSize":20},
  {"type":"text","id":"u","x":0,"y":80,"content":"Acme","letterSpacing":2,"fontSize":20}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svg := exportedSVG(t, sourceOf(doc))
	for _, want := range []string{
		`clip-path="url(#`,
		`transform="matrix(`,
		`fill="#112233" fill-opacity="0.25"`,
		`fill-rule="evenodd"`,
		`stroke-linecap="round"`,
		`stroke-opacity="0.5"`,
		`font-family="system-ui, sans-serif"`,
		`letter-spacing="2"`,
	} {
		if !strings.Contains(svg, want) {
			t.Errorf("no %s in:\n%s", want, svg)
		}
	}
	// The wordmark in a font at hand is outlines; the system font, which has
	// no file to take them from, stays text.
	if got := strings.Count(svg, "<text "); got != 1 {
		t.Errorf("%d text elements, want 1:\n%s", got, svg)
	}
}

func TestSVGExportWritesShadows(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
 {"type":"ellipse","id":"e","x":0,"y":0,"width":40,"height":40,"fill":"#112233",
  "effect":{"type":"shadow","offset":{"x":4,"y":6},"blur":8,"color":"#000000"}},
 {"type":"rectangle","id":"r","x":60,"y":0,"width":40,"height":40,"fill":"#112233",
  "effect":{"type":"shadow","offset":{"x":4,"y":6},"blur":8,"color":"#000000"}}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svg := exportedSVG(t, sourceOf(doc))
	// The ellipse is filtered from what it paints; the rectangle casts its box,
	// kept outside it.
	shaped := regexp.MustCompile(`<g filter="url\(#(filter\d+)\)"><ellipse `).FindStringSubmatch(svg)
	if shaped == nil || !regexp.MustCompile(`<filter id="`+shaped[1]+`"[^>]*filterUnits="userSpaceOnUse"[^>]*><feGaussianBlur in="SourceAlpha" stdDeviation="4"/>`).MatchString(svg) {
		t.Errorf("the ellipse has no shadow filter:\n%s", svg)
	}
	if !regexp.MustCompile(`<g clip-path="url\(#clip\d+\)"><path fill-rule="evenodd" d="[^"]+" fill="#000000" filter="url\(#filter\d+\)"/></g>`).MatchString(svg) {
		t.Errorf("the rectangle has no box shadow:\n%s", svg)
	}
}

func TestSVGExportReportsWhatItDoesNotHold(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
 {"type":"rectangle","id":"a","name":"Cat body","x":0,"y":0,"width":40,"height":40,"fill":"#112233","effect":{"type":"noise"}},
 {"type":"ellipse","id":"b","name":"Left ear","x":50,"y":0,"width":40,"height":40,"fill":"#112233","effect":[{"type":"noise"},{"type":"background_blur","radius":8}]},
 {"type":"ellipse","id":"c","name":"Right ear","x":100,"y":0,"width":40,"height":40,"effect":{"type":"noise"}},
 {"type":"ellipse","id":"d","name":"Paw","x":150,"y":0,"width":40,"height":40,"effect":{"type":"noise"}},
 {"type":"rectangle","id":"e","name":"Sun","x":0,"y":50,"width":40,"height":40,"fill":{"type":"gradient","gradientType":"angular","colors":[{"color":"#FF0000","position":0},{"color":"#0000FF","position":1}]}},
 {"type":"rectangle","id":"f","name":"Rule","x":50,"y":50,"width":40,"height":40,"stroke":"#000000","strokeWidth":{"top":2}},
 {"type":"rectangle","id":"g","name":"Unseen","x":100,"y":50,"width":40,"height":40,"enabled":false,"effect":{"type":"noise"}}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, unsupported := SVG(sourceOf(doc))
	want := []string{
		"noise left out on Cat body, Left ear and 2 more",
		"background blur left out on Left ear",
		"angular gradient painted as its first colour on Sun",
		"stroke drawn at its widest on every side of Rule",
	}
	if !slices.Equal(unsupported, want) {
		t.Errorf("unsupported = %q, want %q", unsupported, want)
	}

	src, _ := htmlSource(t)
	if _, unsupported := SVG(src); len(unsupported) != 0 {
		t.Errorf("a design SVG holds whole reports %q", unsupported)
	}
}
