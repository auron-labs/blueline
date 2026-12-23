package session

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func readCapture(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "dom_capture.json"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// romlinSession opens the Romlin design, which has the Romlin design system
// attached, in a temporary project.
func romlinSession(t *testing.T) *Session {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"romlin.lib.ble", "romlin.ble"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "fixtures", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil { //nolint:gosec // G703: test writes fixtures under t.TempDir
			t.Fatal(err)
		}
	}
	f, err := os.Open(filepath.Join(dir, "romlin.ble"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	doc, err := ble.Parse(f, dir)
	if err != nil {
		t.Fatal(err)
	}
	return New(doc)
}

func importPayload(s *Session, data []byte, x, y float64) error {
	capture, err := PrepareDOMCapture(data)
	if err != nil {
		return err
	}
	_, err = s.ImportDOMCapture(capture, x, y)
	return err
}

func plainSession(t *testing.T) *Session {
	t.Helper()
	d := ble.NewDocument()
	d.SetDir(t.TempDir())
	s := New(d)
	return s
}

func importedPage(t *testing.T, s *Session) *ble.Node {
	t.Helper()
	before := s.WS.UndoDepth()
	if err := importPayload(s, readCapture(t), 1000, 40); err != nil {
		t.Fatal(err)
	}
	if got := s.WS.UndoDepth() - before; got != 1 {
		t.Fatalf("import took %d undo steps, want 1", got)
	}
	return s.Doc.Children[len(s.Doc.Children)-1]
}

func child(t *testing.T, n *ble.Node, path ...string) *ble.Node {
	t.Helper()
	for _, name := range path {
		var next *ble.Node
		for _, c := range n.Children() {
			if c.Str("name") == name && next == nil {
				next = c
			}
		}
		if next == nil {
			t.Fatalf("%s has no child %q", n.ID, name)
		}
		n = next
	}
	return n
}

func TestImportDOMCaptureBuildsLayers(t *testing.T) {
	s := plainSession(t)
	page := importedPage(t, s)

	if x, _ := page.Num("x"); x != 1000 || page.Type != "frame" || page.Str("name") != "Test page" {
		t.Fatalf("page = %s %q at x=%g", page.Type, page.Str("name"), x)
	}
	ids := map[string]bool{}
	page.Each(func(n *ble.Node) bool {
		if ids[n.ID] {
			t.Errorf("duplicate id %q", n.ID)
		}
		ids[n.ID] = true
		return true
	})
	card := child(t, page, "div.card")
	var paragraphs []string
	for _, p := range card.Children() {
		if p.Str("name") == "p" {
			paragraphs = append(paragraphs, p.ID)
		}
	}
	if len(paragraphs) != 2 || paragraphs[0] == paragraphs[1] {
		t.Fatalf("repeated <p> elements got ids %v", paragraphs)
	}

	// Flex container: auto layout with the page's gap and padding, children
	// in flow without coordinates, the absolute one placed.
	header := child(t, page, "header.top")
	if header.Str("layout") != "horizontal" || header.Str("justifyContent") != "space_between" || header.Str("alignItems") != "center" {
		t.Errorf("header layout = %v", maps.Collect(header.Props()))
	}
	if gap, _ := header.Num("gap"); gap != 16 {
		t.Errorf("gap = %v", header.Value("gap"))
	}
	padding, _ := header.Value("padding").([]any)
	if len(padding) != 4 || padding[2] != 17.0 { // 16 + the 1px bottom border
		t.Errorf("padding = %v", header.Value("padding"))
	}
	if title := child(t, header, "Games"); title.Has("x") || title.Str("width") != "fit_content" {
		t.Errorf("flow child = %v", maps.Collect(title.Props()))
	}
	badge := child(t, header, "div.badge")
	if badge.Str("layoutPosition") != "absolute" || !badge.Has("x") {
		t.Errorf("absolute child = %v", maps.Collect(badge.Props()))
	}
	aside := child(t, page, "aside")
	if aside.Str("layout") != "vertical" || aside.Str("alignItems") != "end" {
		t.Errorf("column layout = %v", maps.Collect(aside.Props()))
	}
	if grow := child(t, aside, "div.grow"); grow.Str("height") != "fill_container" {
		t.Errorf("flex-grow child = %v", maps.Collect(grow.Props()))
	}
	if page.Str("layout") != "none" {
		t.Errorf("block container must not flow: %v", page.Value("layout"))
	}

	// Card: border, radius, shadows, clip.
	if card.Value("stroke") != "#F4F0FA" || card.Value("strokeWidth") != 2.0 || card.Value("strokeAlignment") != "inner" {
		t.Errorf("card stroke = %v %v", card.Value("stroke"), card.Value("strokeWidth"))
	}
	if card.Value("cornerRadius") != 8.0 || card.Value("clip") != true {
		t.Errorf("card radius/clip = %v %v", card.Value("cornerRadius"), card.Value("clip"))
	}
	effects, _ := card.Value("effect").([]any)
	if len(effects) != 2 {
		t.Fatalf("effects = %v", card.Value("effect"))
	}
	outer, inner := effects[0].(map[string]any), effects[1].(map[string]any)
	if outer["shadowType"] != "outer" || outer["blur"] != 12.0 || outer["color"] != "#00000040" ||
		outer["offset"].(map[string]any)["y"] != 4.0 || inner["shadowType"] != "inner" || inner["spread"] != 2.0 {
		t.Errorf("shadows = %v", effects)
	}
	if w, _ := header.Value("strokeWidth").(map[string]any); w["bottom"] != 1.0 || w["top"] != 0.0 {
		t.Errorf("header border widths = %v", header.Value("strokeWidth"))
	}

	// Text: font properties, wrapping and alignment.
	title := child(t, card, "Zelda")
	if title.Value("fontFamily") != "Georgia" || title.Value("fontSize") != 20.0 || title.Value("fontWeight") != 700.0 {
		t.Errorf("title font = %v", maps.Collect(title.Props()))
	}
	nav := child(t, header, "Library")
	if nav.Value("letterSpacing") != 0.5 || nav.Value("underline") != true {
		t.Errorf("nav font = %v", maps.Collect(nav.Props()))
	}
	wrapped := card.Children()[3].Children()[0]
	if wrapped.Str("textGrowth") != "fixed-width" || wrapped.Str("textAlign") != "center" || wrapped.Value("lineHeight") != 1.286 {
		t.Errorf("wrapped text = %v", maps.Collect(wrapped.Props()))
	}

	// Image: copied into the project and referenced as a fill.
	cover := child(t, card, "img")
	fill, _ := cover.Value("fill").(map[string]any)
	file, _ := fill["url"].(string)
	if fill["type"] != "image" || fill["mode"] != "cover" || !strings.HasSuffix(file, ".png") {
		t.Fatalf("image fill = %v", cover.Value("fill"))
	}
	if w, h, err := render.NewImageCache().Info(s.Doc, file); err != nil || w != 4 || h != 3 {
		t.Errorf("copied image: %dx%d, %v", w, h, err)
	}

	// Inline SVG: one path per shape, mapped from the view box.
	icon := child(t, page, "svg.icon")
	if len(icon.Children()) != 2 {
		t.Fatalf("svg children = %d", len(icon.Children()))
	}
	stroke := icon.Children()[0]
	if stroke.Type != "path" || stroke.Str("geometry") != "M5 12h14" || stroke.Value("strokeWidth") != 2.0 ||
		stroke.Value("strokeLinecap") != "round" || stroke.Has("strokeCap") || stroke.Has("fill") {
		t.Errorf("svg path = %v", maps.Collect(stroke.Props()))
	}

	// Without an attached system everything stays literal.
	if got, _ := card.Value("fill").(string); got != "#302A39" {
		t.Errorf("card fill = %v", card.Value("fill"))
	}
	if !strings.Contains(s.Status, "Imported") || strings.Contains(s.Status, "bound") {
		t.Errorf("status = %q", s.Status)
	}
}

func TestImportDOMCaptureBindsTokensOfTheAttachedSystem(t *testing.T) {
	s := romlinSession(t)
	page := importedPage(t, s)
	card := child(t, page, "div.card")
	header := child(t, page, "header.top")

	if page.Value("fill") != "$romlin:color.surface.page" || card.Value("fill") != "$romlin:color.surface.card" {
		t.Errorf("fills = %v %v", page.Value("fill"), card.Value("fill"))
	}
	if card.Value("stroke") != "$romlin:color.ink" || card.Value("cornerRadius") != "$romlin:radius.md" {
		t.Errorf("card stroke/radius = %v %v", card.Value("stroke"), card.Value("cornerRadius"))
	}
	if header.Value("gap") != "$romlin:space.md" {
		t.Errorf("gap = %v", header.Value("gap"))
	}
	padding, _ := header.Value("padding").([]any)
	if len(padding) != 4 || padding[0] != "$romlin:space.md" || padding[2] != 17.0 {
		t.Errorf("padding = %v", header.Value("padding"))
	}
	games := child(t, header, "Games")
	if games.Value("fill") != "$romlin:color.ink" || games.Value("fontFamily") != "$romlin:type.body.family" ||
		games.Value("fontSize") != "$romlin:type.body.size" || games.Value("fontWeight") != "$romlin:type.body.weight" {
		t.Errorf("text tokens = %v", maps.Collect(games.Props()))
	}
	if got, _ := child(t, header, "div.badge").Value("fill").(string); !strings.HasPrefix(got, "$romlin:") {
		t.Errorf("badge fill = %v", got)
	}
	// Values the system has no token for stay literal.
	if title := child(t, card, "Zelda"); title.Value("fontSize") != 20.0 || title.Value("fontWeight") != 700.0 {
		t.Errorf("unmatched type = %v", maps.Collect(title.Props()))
	}
	if !strings.Contains(s.Status, "bound to tokens") {
		t.Errorf("status = %q", s.Status)
	}

	// The design check agrees: nothing imported is left as a copied value.
	imported := map[string]bool{}
	page.Each(func(n *ble.Node) bool { imported[n.ID] = true; return true })
	for _, f := range s.Doc.NewBindingCheck().Layer(page) {
		if imported[f.NodeID] && f.Kind == ble.FindingLiteral {
			t.Errorf("literal left on %s: %+v", f.NodeID, f)
		}
	}
}

func TestImportDOMCaptureSelectsAndRevealsThePage(t *testing.T) {
	s := plainSession(t)
	page := importedPage(t, s)
	if !s.RevealSelection {
		t.Error("an import did not ask for its page to be brought into view")
	}
	if got := s.SelectionNodes(); len(got) != 1 || got[0].Node != page {
		t.Errorf("selection after import = %v, want the imported page", s.Sel)
	}
}

func TestImportDOMCaptureUndoRemovesTheLayers(t *testing.T) {
	s := romlinSession(t)
	before := s.Doc.NodeCount()
	importedPage(t, s)
	s.WS.Undo()
	if s.Doc.NodeCount() != before {
		t.Fatalf("undo left %d nodes, want %d", s.Doc.NodeCount(), before)
	}
}

func TestImportDOMCaptureRejectsBadPayloads(t *testing.T) {
	s := plainSession(t)
	before := s.Doc.NodeCount()
	for name, payload := range map[string]string{
		"not json":         "{bad",
		"no root":          `{"url":"x"}`,
		"negative trimmed": `{"root":{"tag":"div","w":10,"h":10},"trimmed":-1}`,
	} {
		if err := importPayload(s, []byte(payload), 0, 0); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	if s.Doc.NodeCount() != before {
		t.Fatal("failed import mutated the document")
	}
}

func TestImportDOMCaptureNeedsASavedDesignForImages(t *testing.T) {
	d := ble.NewDocument()
	s := New(d)
	if err := importPayload(s, readCapture(t), 0, 0); err == nil || !strings.Contains(err.Error(), "save the design") {
		t.Fatalf("err = %v", err)
	}
	if d.NodeCount() != 0 {
		t.Fatal("failed import mutated the document")
	}
}

func TestImportDOMCaptureFetchesImagesThePageCouldNotRead(t *testing.T) {
	png := readCapturePNG(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ok.png" {
			_, _ = w.Write(png)
			return
		}
		_, _ = w.Write([]byte("not an image"))
	}))
	defer server.Close()
	payload := `{"root":{"tag":"div","name":"div","w":100,"h":100,"children":[
		{"tag":"img","name":"a","w":10,"h":10,"src":"` + server.URL + `/ok.png"},
		{"tag":"img","name":"b","w":10,"h":10,"src":"` + server.URL + `/bad.png"},
		{"tag":"img","name":"c","w":10,"h":10,"src":"file:///etc/passwd"}]}}`
	s := plainSession(t)
	if err := importPayload(s, []byte(payload), 0, 0); err != nil {
		t.Fatal(err)
	}
	page := s.Doc.Children[0]
	if !child(t, page, "a").Has("fill") || child(t, page, "b").Has("fill") || child(t, page, "c").Has("fill") {
		t.Errorf("fills: %v %v %v", child(t, page, "a").Value("fill"), child(t, page, "b").Value("fill"), child(t, page, "c").Value("fill"))
	}
	if !strings.Contains(s.Status, "2 images could not be copied") {
		t.Errorf("status = %q", s.Status)
	}
}

func readCapturePNG(t *testing.T) []byte {
	t.Helper()
	capture, err := PrepareDOMCapture(readCapture(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range capture.imageData {
		return data
	}
	t.Fatal("fixture has no image")
	return nil
}

func TestFreeSpotIsRightOfExistingContent(t *testing.T) {
	s := plainSession(t)
	if x, y := s.FreeSpot(); x != 0 || y != 0 {
		t.Fatalf("empty canvas spot = %g,%g", x, y)
	}
	_ = s.WS.EditSimple("Add", func(d *ble.Document) {
		d.AddChild(nil, ble.NewNode("a", "frame", map[string]any{"x": 100.0, "y": 50.0, "width": 300.0, "height": 200.0}))
	})
	s.InvalidateLayout()
	if x, y := s.FreeSpot(); x != 480 || y != 50 {
		t.Fatalf("spot = %g,%g", x, y)
	}
}

func TestImportedFontFamily(t *testing.T) {
	installed := func(names ...string) func(string) bool {
		return func(f string) bool { return slices.Contains(names, f) }
	}
	const system = `-apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif`
	for _, tc := range []struct {
		name, css string
		have      func(string) bool
		want      string
	}{
		{"system stack uses the installed stand-in for Arial", system, installed("Liberation Sans", "DejaVu Sans"), "Liberation Sans"},
		{"system stack prefers an installed named family", system, installed("Roboto", "Liberation Sans"), "Roboto"},
		{"system stack with nothing installed keeps the keyword", system, installed("DejaVu Sans"), "-apple-system"},
		{"monospace stack", `ui-monospace, SFMono-Regular, "Liberation Mono", monospace`, installed("Liberation Mono"), "Liberation Mono"},
		{"named first family is kept even when missing", `Inter, Arial, sans-serif`, installed("Liberation Sans"), "Inter"},
		{"empty", "", installed(), ""},
	} {
		if got := importedFontFamily(tc.css, tc.have); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestImportDOMCaptureKeepsFormControlText(t *testing.T) {
	payload := `{"root":{"tag":"html","name":"Form","x":0,"y":0,"w":300,"h":100,"bg":"rgb(255,255,255)","children":[
		{"tag":"input","name":"input#q","x":10,"y":10,"w":200,"h":36,"bg":"rgb(255,255,255)","children":[
			{"tag":"#text","name":"text","text":"Search runs...","x":9,"y":9,"w":120,"h":18,"lines":1,
			 "font":{"family":"Arial","size":14,"weight":"400","style":"normal","color":"rgb(120,120,120)","align":"start"}}]}]}}`
	s := plainSession(t)
	if err := importPayload(s, []byte(payload), 0, 0); err != nil {
		t.Fatal(err)
	}
	input := child(t, s.Doc.Children[len(s.Doc.Children)-1], "input#q")
	if input.Type != "frame" || len(input.Children()) != 1 || input.Children()[0].Str("content") != "Search runs..." {
		t.Fatalf("input = %s with %d children", input.Type, len(input.Children()))
	}
}

func TestImportDOMCaptureKeepsTheSpacingMarginsGave(t *testing.T) {
	// The page's gap is 16, but the second child's negative margin pulls it
	// back to touch the first: the layout model has no margins.
	payload := `{"root":{"tag":"html","name":"Page","x":0,"y":0,"w":300,"h":200,"bg":"rgb(255,255,255)",
		"flex":{"dir":"column","gap":16,"padding":[0,0,0,0],"justify":"normal","align":"normal"},"children":[
		{"tag":"div","name":"first","x":0,"y":0,"w":300,"h":50,"bg":"rgb(0,0,0)"},
		{"tag":"div","name":"second","x":0,"y":50,"w":300,"h":50,"bg":"rgb(10,10,10)"}]}}`
	s := plainSession(t)
	if err := importPayload(s, []byte(payload), 0, 0); err != nil {
		t.Fatal(err)
	}
	page := s.Doc.Children[len(s.Doc.Children)-1]
	if gap := page.NumOr("gap", 0); gap != 0 {
		t.Errorf("gap = %v, want 0", gap)
	}
}
