package session

import (
	"blueline/internal/ble"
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
