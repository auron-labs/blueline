package editor

import (
	"blueline/internal/ble"
	"fmt"
	"strings"
	"testing"
)

// outline writes a layer tree one layer a line: depth, type, name and, for
// text, content.
func outline(n *ble.Node, depth int, out *strings.Builder) {
	fmt.Fprintf(out, "%s%s %s", strings.Repeat("  ", depth), n.Type, n.Str("name"))
	if n.Type == "text" {
		fmt.Fprintf(out, " %q", n.Str("content"))
	}
	out.WriteByte('\n')
	for _, c := range n.Children() {
		outline(c, depth+1, out)
	}
}

func TestPasteHTMLSnippet(t *testing.T) {
	doc := ble.NewDocument()
	doc.SetDir(t.TempDir())
	s := newCanvas(doc)
	const pixel = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="
	s.pasteRaw(`<div class="card" style="padding: 16px; width: 360px">
		<h1>Sign <em>in</em></h1>
		<script>alert(1)</script>
		<p style="color: #ff0000">`+strings.Repeat("Use your work account. ", 5)+`</p>
		<div style="display:flex; gap:8px">
			<button>Cancel</button>
			<button style="background:#2563eb;color:white">Continue</button>
		</div>
		<img src="`+pixel+`" alt="Logo" width="40">
		<img src="/missing.png" alt="Map">
	</div>`, false)

	if got := s.WS.UndoDepth(); got != 1 {
		t.Fatalf("undo steps = %d (%s)", got, s.Status)
	}
	if len(doc.Children) != 1 {
		t.Fatalf("top-level layers = %d", len(doc.Children))
	}
	root := doc.Children[0]
	var got strings.Builder
	outline(root, 0, &got)
	want := `frame div.card
  frame h1
    text Sign in "Sign in"
  frame p
    text Use your work account. Use your … "` + strings.TrimSpace(strings.Repeat("Use your work account. ", 5)) + `"
  frame div
    frame button
      text Cancel "Cancel"
    frame button
      text Continue "Continue"
  rectangle Logo
  frame Map
    text Map "Map"
`
	if got.String() != want {
		t.Fatalf("tree:\n%s\nwant:\n%s", got.String(), want)
	}
	if len(s.Sel) != 1 || s.Sel[0] != root.ID {
		t.Errorf("selection = %v, want %s", s.Sel, root.ID)
	}
	row := root.Children()[2]
	if gap, _ := row.Num("gap"); row.Str("layout") != "horizontal" || gap != 8 || root.Str("layout") != "vertical" {
		t.Errorf("root %s, row %s gap %v", root.Str("layout"), row.Str("layout"), gap)
	}
	if fill := row.Children()[1].Str("fill"); fill != "#2563EB" {
		t.Errorf("button fill = %q", fill)
	}
	if logo := root.Children()[3]; !logo.Has("fill") || logo.Value("width") != 40.0 || logo.Value("height") != 40.0 {
		t.Errorf("image = %v %v %v", logo.Value("fill"), logo.Value("width"), logo.Value("height"))
	}
	if err := doc.Validate(); err != nil {
		t.Fatal(err)
	}
	// Wrapped text makes room for itself: nothing overlaps the next block.
	s.InvalidateLayout()
	laid := s.layout()
	kids := laid.Roots[0].Children
	for i := 1; i < len(kids); i++ {
		above, below := laid.Boxes.At(kids[i-1]), laid.Boxes.At(kids[i])
		if above.H <= 0 || below.Y < above.Y+above.H {
			t.Errorf("layer %d %+v overlaps %+v", i, below, above)
		}
	}
	if text := laid.Boxes.At(kids[1].Children[0]); text.W != 328 || text.H < 30 {
		t.Errorf("paragraph text = %+v, want wrapped in the card's content width", text)
	}
	if !s.WS.Undo() || len(doc.Children) != 0 {
		t.Fatal("undo did not remove the paste")
	}
}
