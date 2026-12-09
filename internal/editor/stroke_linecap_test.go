package editor

import (
	"blueline/internal/ble"
	"blueline/internal/markup"
	"blueline/internal/render"
	"blueline/internal/session"
	"bytes"
	"image"
	"strings"
	"testing"

	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

func strokedPathDoc(t *testing.T, strokeProps string) *ble.Document {
	t.Helper()
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[{"id":"p","type":"path","x":20,"y":40,"width":60,"height":20,
"geometry":"M0 10 L60 10","fill":"#00000000","stroke":"#000000","strokeWidth":16,`+strokeProps+`}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func renderDoc(doc *ble.Document) *image.RGBA {
	images := render.NewImageCache()
	tt := ui.NewTester(func() {
		ui.Box().Style(style.Width(100), style.Height(100)).Draw(func(p *ui.Painter, _ ui.Rect) {
			laid := doc.Layout(ble.EstimateMeasurer{})
			boxes, roots := laid.Boxes, laid.Roots
			render.Draw(doc, p, boxes, roots, ble.EstimateMeasurer{}, images, 1)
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
		s := session.New(strokedPathDoc(t, props))
		out := exportMarkup(t, s, markup.Options{})
		var html string
		var htmlSb62 strings.Builder
		for _, data := range out.Files {
			htmlSb62.WriteString(string(data))
		}
		html += htmlSb62.String()
		if !strings.Contains(html, "stroke-linecap:round") && !strings.Contains(html, `stroke-linecap="round"`) {
			t.Errorf("%s: no round linecap in export", props)
		}
		if !strings.Contains(html, "bevel") {
			t.Errorf("%s: no bevel linejoin in export", props)
		}
	}
}
