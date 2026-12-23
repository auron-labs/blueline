package markup

import (
	"blueline/internal/ble"
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"strings"
	"testing"
)

func exportedSVG(t *testing.T, src Source) string {
	t.Helper()
	data := SVG(src)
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
 {"type":"polygon","id":"c","x":100,"y":0,"width":40,"height":40,"fill":"#112233"}]}`), t.TempDir())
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
	if svg := exportedSVG(t, sourceOf(doc)); !strings.Contains(svg, `transform="translate(0 0) scale(5 5)"`) {
		t.Errorf("the path is not placed by its view box:\n%s", svg)
	}
}
