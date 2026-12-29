package editor

import (
	"blueline/internal/ble"
	"blueline/internal/markup"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/auron-labs/mygo/ui"
)

func TestImportSVGWithRepeatedElements(t *testing.T) {
	s := newCanvas(ble.NewDocument())
	svg := `<svg xmlns="http://www.w3.org/2000/svg"><rect width="10" height="10"/><rect x="20" width="10" height="10"/></svg>`
	if err := s.ImportSVGString(svg, "two.svg"); err != nil {
		t.Fatal(err)
	}
	if got := s.Doc.NodeCount(); got != 3 {
		t.Fatalf("nodes = %d, want the group and two rectangles", got)
	}
}

// TestImportExport exercises SVG import into editable layers plus
// SVG/HTML/PNG export round-trips.
func TestImportExport(t *testing.T) {
	dir := t.TempDir()
	svg := `<svg width="100" height="60"><rect x="0" y="0" width="100" height="60" fill="#FF0000"/><circle cx="30" cy="30" r="10" fill="#00FF00"/><text x="5" y="20" font-size="12">Hi</text><path d="M0 0 L10 10 Z" stroke="#000" stroke-width="2"/></svg>`
	sp := filepath.Join(dir, "in.svg")
	_ = os.WriteFile(sp, []byte(svg), 0o644)

	d := ble.NewDocument()
	d.SetDir(dir)
	s := newCanvas(d)
	if err := s.ImportSVGFile(sp); err != nil {
		t.Fatal(err)
	}
	if d.NodeCount() < 4 {
		t.Fatalf("svg import produced %d nodes", d.NodeCount())
	}
	var kinds []string
	d.Children[0].Each(func(n *ble.Node) bool { kinds = append(kinds, n.Type); return true })
	joined := strings.Join(kinds, ",")
	for _, want := range []string{"rectangle", "ellipse", "text", "path"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %s in %s", want, joined)
		}
	}
	if err := d.Validate(); err != nil {
		t.Fatalf("invalid after import: %v", err)
	}

	out := filepath.Join(dir, "out.svg")
	if _, err := s.Export(out, "svg", 0); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(out)
	if !strings.Contains(string(data), "<rect") || !strings.Contains(string(data), "<ellipse") {
		t.Fatalf("svg export lacks shapes:\n%s", data)
	}
	h := filepath.Join(dir, "out.html")
	if _, err := s.ExportHTMLAs(h, markup.Options{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(must(os.ReadFile(h)), "font-size") {
		t.Fatal("html export missing text styles")
	}
}

func TestImportSVGKeepsRectAndTextPositions(t *testing.T) {
	s := newCanvas(ble.NewDocument())
	svg := `<svg xmlns="http://www.w3.org/2000/svg"><text x="5" y="8">Hi</text><rect x="20" y="30" width="10" height="10"/></svg>`
	if err := s.ImportSVGString(svg, "pos.svg"); err != nil {
		t.Fatal(err)
	}
	group := s.Doc.Children[0]
	text, rect := group.Children()[0], group.Children()[1]
	// SVG places text by its baseline, a layer by its top.
	baseline := text.NumOr("y", 0) + float64(ui.Font{Size: 16}.Metrics().Ascent)
	if dx, dy := rect.NumOr("x", 0)-text.NumOr("x", 0), rect.NumOr("y", 0)-baseline; dx != 15 || math.Abs(dy-22) > 0.01 {
		t.Errorf("rect offset from the text's baseline = %v,%v, want 15,22", dx, dy)
	}
	if text.Str("width") != "fit_content" || text.Str("height") != "fit_content" {
		t.Errorf("text sizing = %v x %v, want fit_content", text.Value("width"), text.Value("height"))
	}
	if len(s.Sel) != 1 || s.FindPath(s.Sel[0]) == nil || s.FindPath(s.Sel[0]).Node != group {
		t.Errorf("selection after import = %v, want the imported group", s.Sel)
	}
}
