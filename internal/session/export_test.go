package session

import (
	"blueline/internal/ble"
	"blueline/internal/markup"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExportSVGLeavesOutUnselectedLayersInTheBox(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
 {"id":"picked","type":"rectangle","x":0,"y":0,"width":100,"height":100,"fill":"#3366FF"},
 {"id":"overlap","type":"rectangle","x":50,"y":50,"width":100,"height":100,"fill":"#AA0000"}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := New(doc)
	if err := s.SelectByID([]string{"picked"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "out.svg")
	if err := s.Export(path, "svg", 0); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	svg := strings.ToUpper(string(data))
	if !strings.Contains(svg, "#3366FF") || strings.Contains(svg, "#AA0000") {
		t.Fatalf("export should hold only the selected layer:\n%s", data)
	}
}

// TestCSSTokenSync covers exporting design variables as CSS custom properties.
func TestCSSTokenSync(t *testing.T) {
	dir := t.TempDir()
	d := ble.NewDocument()
	d.SetDir(dir)
	d.Variables = map[string]*ble.Variable{
		"accent": {Type: "color", Value: "#3366FF"},
		"pad":    {Type: "number", Value: 12.0},
	}
	s := New(d)

	h := filepath.Join(dir, "out.html")
	if _, err := s.ExportHTMLAs(h, markup.Options{}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(h)
	if err != nil {
		t.Fatal(err)
	}
	out := string(data)
	if !strings.Contains(out, "--accent:#3366FF") || !strings.Contains(out, "--pad:12px") {
		t.Fatalf("html export missing tokens:\n%s", out[:400])
	}
}

func TestNodeSVGOfATurnedLayerShowsAllOfIt(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
 {"id":"bar","type":"rectangle","x":10,"y":20,"width":100,"height":10,"rotation":90,"fill":"#3366FF"}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	data, err := New(doc).NodeSVG("bar")
	if err != nil {
		t.Fatal(err)
	}
	// Turned a quarter, the bar stands upright.
	if !strings.Contains(string(data), `viewBox="0 0 10 100"`) {
		t.Errorf("%s", data)
	}
}
