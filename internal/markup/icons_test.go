package markup

import (
	"blueline/internal/ble"
	"blueline/internal/icons"
	"strings"
	"testing"
)

func TestHTMLExportInlinesEachLibrary(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[{"id":"page","type":"frame","layout":"vertical","width":100,"height":200,"children":[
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

const (
	markupIconifyMono     = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="currentColor" d="M10 20v-6h4v6h5v-8h3L12 3L2 12h3v8z"/></svg>`
	markupIconifyGradient = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><defs><linearGradient id="grad"><stop offset="0" stop-color="#ff0000"/><stop offset="1" stop-color="#0000ff"/></linearGradient></defs><path fill="url(#grad)" d="M0 0h24v24H0z"/></svg>`
)

func iconifyExportModel(t *testing.T, svg, name string) *htmlElem {
	t.Helper()
	if err := icons.StoreIconifySVG(name, []byte(svg)); err != nil {
		t.Fatal(err)
	}
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[{"id":"page","type":"frame","layout":"vertical","width":60,"height":60,"children":[
{"id":"one","type":"icon","width":24,"height":24,"fill":"#123456","library":"iconify","icon":"`+name+`"},
{"id":"two","type":"icon","width":24,"height":24,"fill":"#123456","library":"iconify","icon":"`+name+`"}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	page := modelOf(sourceOf(doc), Options{})
	for len(page.Children) == 1 {
		page = page.Children[0]
	}
	return page
}

func TestHTMLExportInlinesMonotoneIconify(t *testing.T) {
	page := iconifyExportModel(t, markupIconifyMono, "mdi:markup-mono")
	icon := page.Children[0]
	if icon.Tag != "svg" || !strings.Contains(icon.Inner, `fill="currentColor"`) {
		t.Fatalf("iconify icon = %+v", icon)
	}
	var fill, color string
	for _, attr := range icon.Attrs {
		if attr[0] == "fill" {
			fill = attr[1]
		}
	}
	for _, prop := range icon.Decls {
		if prop.Prop == "color" {
			color = prop.Value
		}
	}
	if fill != "currentColor" || color != "#123456" {
		t.Errorf("fill %q color %q", fill, color)
	}
}

func TestHTMLExportRewritesRepeatedIconifyIDs(t *testing.T) {
	page := iconifyExportModel(t, markupIconifyGradient, "mdi:markup-gradient")
	first, second := page.Children[0], page.Children[1]
	if first.Tag != "svg" || first.Inner == second.Inner {
		t.Fatalf("identical ids in repeated artwork:\n%s\n%s", first.Inner, second.Inner)
	}
	if !strings.Contains(first.Inner, `id="grad-i`) || !strings.Contains(first.Inner, `url(#grad-i`) {
		t.Errorf("first artwork ids were not rewritten: %s", first.Inner)
	}
	for _, attr := range first.Attrs {
		if attr[0] == "fill" {
			t.Errorf("palette artwork was recoloured with %v", attr)
		}
	}
}

func TestSVGExportRewritesRepeatedIconifyIDs(t *testing.T) {
	if err := icons.StoreIconifySVG("mdi:markup-svg", []byte(markupIconifyGradient)); err != nil {
		t.Fatal(err)
	}
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[{"id":"page","type":"frame","layout":"vertical","width":60,"height":60,"children":[
{"id":"one","type":"icon","width":24,"height":24,"library":"iconify","icon":"mdi:markup-svg"},
{"id":"two","type":"icon","width":24,"height":24,"library":"iconify","icon":"mdi:markup-svg"}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	out := SVG(sourceOf(doc))
	if strings.Count(out, `id="grad-`) != 2 || strings.Count(out, `url(#grad-`) != 2 {
		t.Fatalf("rewritten ids missing from SVG export:\n%s", out)
	}
	if strings.Contains(out, `id="grad"`) || strings.Contains(out, `url(#grad)`) {
		t.Errorf("unrewritten artwork id remains:\n%s", out)
	}
}

func TestSVGExportWiresIconifyCurrentColorToInk(t *testing.T) {
	if err := icons.StoreIconifySVG("mdi:markup-ink", []byte(markupIconifyMono)); err != nil {
		t.Fatal(err)
	}
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[{"id":"page","type":"frame","width":60,"height":60,"children":[{"id":"one","type":"icon","width":24,"height":24,"fill":"#123456","library":"iconify","icon":"mdi:markup-ink"}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	out := SVG(sourceOf(doc))
	if !strings.Contains(out, `color="#123456"`) || !strings.Contains(out, `fill="currentColor"`) {
		t.Fatalf("currentColor was not wired to the node ink:\n%s", out)
	}
}

func TestUnavailableIconifyFallsBackInMarkup(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[{"id":"page","type":"frame","width":60,"height":60,"children":[{"id":"missing","type":"icon","width":24,"height":24,"library":"iconify","icon":"mdi:not-loaded-export"}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	page := modelOf(sourceOf(doc), Options{})
	var svgs int
	var count func(*htmlElem)
	count = func(e *htmlElem) {
		if e.Tag == "svg" {
			svgs++
		}
		for _, child := range e.Children {
			count(child)
		}
	}
	count(page)
	if svgs != 0 {
		t.Errorf("unloaded iconify icon was exported as artwork")
	}
}

func TestRewriteXMLIDsDoesNotMatchDataIDOrCascade(t *testing.T) {
	inner := `<g data-id="keep"><path id="a"/><path id="a-i1" fill="url(#a-i1)"/><path fill="url(#a)"/></g>`
	got := rewriteXMLIDs(inner, "i1")
	for _, want := range []string{`data-id="keep"`, `id="a-i1"`, `id="a-i1-i1"`, `url(#a-i1)`, `url(#a-i1-i1)`} {
		if !strings.Contains(got, want) {
			t.Errorf("rewritten fragment lacks %q: %s", want, got)
		}
	}
	if strings.Count(got, `id="a-i1"`) != 1 || strings.Count(got, `id="a-i1-i1"`) != 1 {
		t.Errorf("rewritten ids collided or cascaded: %s", got)
	}
}
