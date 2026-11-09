package editor

import (
	"bytes"
	"image"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"penpoc/internal/pen"
)

func strokedPathDoc(t *testing.T, strokeProps string) *pen.Document {
	t.Helper()
	pen.TextMeasure = pen.EstimateMeasurer{}
	doc, err := pen.Parse(strings.NewReader(`{"version":"2.22","children":[{"id":"p","type":"path","x":20,"y":40,"width":60,"height":20,
"geometry":"M0 10 L60 10","fill":"#00000000","stroke":"#000000","strokeWidth":16,`+strokeProps+`}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func renderDoc(doc *pen.Document) *image.RGBA {
	images := NewImageCache()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Width(100).Height(100).Draw(func(p *ui.Painter, r ui.Rect) {
			boxes, roots := doc.Layout(pen.TextMeasure)
			renderDocument(doc, p, boxes, roots, pen.TextMeasure, images, 1)
		})
	}, 100, 100)
	tt.Frame()
	return tt.Image()
}

func TestStrokeLinecapRendersAndLegacyNameMatches(t *testing.T) {
	butt := renderDoc(strokedPathDoc(t, `"strokeLinecap":"butt"`))
	round := renderDoc(strokedPathDoc(t, `"strokeLinecap":"round"`))
	legacy := renderDoc(strokedPathDoc(t, `"strokeCap":"round"`))
	if bytes.Equal(butt.Pix, round.Pix) {
		t.Error("strokeLinecap round renders the same as butt")
	}
	if !bytes.Equal(round.Pix, legacy.Pix) {
		t.Error("legacy strokeCap round renders differently from strokeLinecap round")
	}
	// The schema name wins when both are present.
	both := renderDoc(strokedPathDoc(t, `"strokeLinecap":"butt","strokeCap":"round"`))
	if !bytes.Equal(both.Pix, butt.Pix) {
		t.Error("legacy strokeCap overrode strokeLinecap")
	}
}

func TestHTMLExportHonoursStrokeLinecapAndLinejoin(t *testing.T) {
	for _, props := range []string{`"strokeLinecap":"round","strokeLinejoin":"bevel"`, `"strokeCap":"round","strokeJoin":"bevel"`} {
		s := newSession(strokedPathDoc(t, props))
		s.refresh()
		out, err := s.buildHTML(defaultHTMLOptions())
		if err != nil {
			t.Fatal(err)
		}
		var html string
		for _, data := range out.Files {
			html += string(data)
		}
		if !strings.Contains(html, "stroke-linecap:round") && !strings.Contains(html, `stroke-linecap="round"`) {
			t.Errorf("%s: no round linecap in export", props)
		}
		if !strings.Contains(html, "bevel") {
			t.Errorf("%s: no bevel linejoin in export", props)
		}
	}
}
