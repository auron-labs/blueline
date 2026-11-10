package markup

import (
	"strings"
	"testing"

	"penpoc/internal/pen"
)

func TestHTMLExportInlinesEachLibrary(t *testing.T) {
	doc, err := pen.Parse(strings.NewReader(`{"version":"2.22","children":[{"id":"page","type":"frame","layout":"vertical","width":100,"height":200,"children":[
{"id":"a","type":"icon","width":24,"height":24,"fill":"#000000","library":"Material Symbols Rounded","icon":"home"},
{"id":"b","type":"icon","width":24,"height":24,"fill":"#000000","library":"phosphor","icon":"house","weight":700},
{"id":"c","type":"icon","width":24,"height":24,"fill":"#000000","library":"phosphor","icon":"nope"}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	page := modelOf(sourceOf(doc), Options{})
	for len(page.Children) == 1 {
		page = page.Children[0]
	}
	material, phosphor, unknown := page.Children[0], page.Children[1], page.Children[2]
	if material.Tag != "svg" || !strings.Contains(material.Inner, "<path") || material.Inner == phosphor.Inner {
		t.Errorf("material icon: %+v", material)
	}
	if phosphor.Tag != "svg" || !strings.Contains(phosphor.Inner, "<path") {
		t.Errorf("phosphor icon: %+v", phosphor)
	}
	if unknown.Tag == "svg" {
		t.Errorf("unknown icon was inlined: %+v", unknown)
	}
}
