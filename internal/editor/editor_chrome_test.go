package editor

import (
	"blueline/internal/agent"
	"blueline/internal/ble"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/auron-labs/mygo/ui"
)

func newChromeTester(t *testing.T, width, height int) (*editorApp, *ui.Tester) {
	t.Helper()
	return newChromeTesterFor(t, newCanvas(ble.NewDocument()), width, height)
}

// newChromeTesterFor shows the editor of cv.
func newChromeTesterFor(t *testing.T, cv *canvas, width, height int) (*editorApp, *ui.Tester) {
	t.Helper()
	before := appPrefs
	t.Cleanup(func() { appPrefs = before })
	appPrefs.Appearance = "dark"
	a := &editorApp{cv: cv}
	a.cv.InvalidateLayout()
	tt := newTester(a.view, float32(width), float32(height))
	return a, tt
}

func TestToolbarPanelTogglesShowAndHidePanels(t *testing.T) {
	a, tt := newChromeTester(t, 1440, 900)
	for _, toggle := range []struct {
		label string
		shown *bool
	}{{"Toggle left sidebar", &a.cv.showLayers}, {"Toggle inspector", &a.cv.showInspector}} {
		if !*toggle.shown {
			t.Fatalf("%s: panel starts hidden", toggle.label)
		}
		for _, want := range []bool{false, true} {
			if err := tt.Click(toggle.label); err != nil {
				t.Fatal(err)
			}
			if *toggle.shown != want {
				t.Fatalf("%s: shown = %v, want %v", toggle.label, *toggle.shown, want)
			}
		}
	}
}

func TestEditorChromeToolsTabsAndZoom(t *testing.T) {
	a, tt := newChromeTester(t, 1440, 900)
	for _, tool := range toolOrder {
		chooseTool(t, tt, tool.label)
		if a.cv.Tool != tool.kind {
			t.Fatalf("%s did not activate its canvas tool", tool.label)
		}
	}
	if err := tt.Click("Assets"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Components") {
		t.Fatal("Assets must expose the component library")
	}
	if err := tt.Click("Tokens"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("This design's variables") {
		t.Fatal("Assets must expose the design's variables")
	}
	if err := tt.Click("Layers"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Layers") {
		t.Fatal("Layers tab did not restore the layer tree")
	}
	oldZoom := a.cv.zoom
	if err := tt.Click("Zoom level"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Zoom in"); err != nil {
		t.Fatal(err)
	}
	if a.cv.zoom <= oldZoom {
		t.Fatal("zoom control did not change the canvas viewport")
	}
	if err := tt.Click("Zoom level"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Zoom out"); err != nil {
		t.Fatal(err)
	}
	if a.cv.zoom != oldZoom {
		t.Fatal("zoom in/out must be reversible")
	}
	if err := tt.Click("Zoom level"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Zoom to 100%"); err != nil {
		t.Fatal(err)
	}
	if a.cv.zoom != 1 {
		t.Fatal("Zoom to 100% must reset the canvas zoom")
	}
}

// chooseTool activates a tool from the tool strip; the shape tools are in the
// shape button's menu.
func chooseTool(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if slices.Contains([]string{"Rectangle", "Ellipse", "Line", "Polygon"}, label) {
		if err := tt.Click("Shape"); err != nil {
			t.Fatal(err)
		}
	}
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
}

func TestEditorChromeCanvasHistoryAndSelection(t *testing.T) {
	a, tt := newChromeTester(t, 1440, 900)
	if err := tt.Click("Layers"); err != nil {
		t.Fatal(err)
	}
	chooseTool(t, tt, "Rectangle")
	canvas, ok := tt.Find("Design canvas")
	if !ok {
		t.Fatal("missing canvas")
	}
	x, y := canvas.X+100, canvas.Y+100
	tt.Press(pt(x, y), 0)
	tt.MoveTo(pt(x+160, y+80))
	tt.Release(pt(x+160, y+80))
	if a.cv.Doc.NodeCount() != 1 {
		t.Fatalf("toolbar drawing created %d nodes, want 1", a.cv.Doc.NodeCount())
	}
	edge := tt.Image().RGBAAt(int(x), int(y+30))
	if edge.B < edge.R+80 {
		t.Fatalf("selection outline is not aligned with the drawn rectangle: %v", edge)
	}
	if err := tt.Click("Undo"); err != nil {
		t.Fatal(err)
	}
	if a.cv.Doc.NodeCount() != 0 {
		t.Fatal("Undo did not remove the drawn rectangle")
	}
	if err := tt.Click("Redo"); err != nil {
		t.Fatal(err)
	}
	if a.cv.Doc.NodeCount() != 1 {
		t.Fatal("Redo did not restore the drawn rectangle")
	}
	settle(tt)
	name := a.cv.Doc.Children[0].Label()
	if err := tt.Click("Hide layer " + name); err != nil {
		t.Fatal(err)
	}
	if a.cv.Doc.Children[0].BoolOr("enabled", true) {
		t.Fatal("layer visibility control did not hide the layer")
	}
	if err := tt.Click("Show layer " + name); err != nil {
		t.Fatal(err)
	}
	if !a.cv.Doc.Children[0].BoolOr("enabled", true) {
		t.Fatal("layer visibility control did not restore the layer")
	}
}

func TestEditorChromeFitsMinimumWindow(t *testing.T) {
	_, tt := newChromeTester(t, 960, 620)
	for _, label := range []string{"Select", "Shape", "Icon", "Undo", "Redo", "Layers", "Assets", "Agent", "Design canvas", "Zoom level", "Export", "Present", "New or open design"} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("%s is missing", label)
		}
		if r.X < 0 || r.Y < 0 || r.X+r.W > 960 || r.Y+r.H > 620 {
			t.Errorf("%s is outside the minimum window: %+v", label, r)
		}
	}
	if err := tt.Click("Zoom level"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Editor settings…"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Scroll to zoom") || !tt.HasText("Reduce motion") {
		t.Fatal("editor settings are unreachable at the minimum size")
	}
}

func TestEditorChromeDocumentActions(t *testing.T) {
	a, tt := newChromeTester(t, 960, 620)
	if err := tt.Click("Export"); err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"Export token JSON…", "Export PNG", "Export JPEG", "Export SVG", "Export HTML", "Export slides ZIP"} {
		if !slices.Contains(tt.Texts(), format) {
			t.Fatalf("export menu omitted %s: %v", format, tt.Texts())
		}
	}
	if !slices.Contains(tt.Texts(), "Save copy as .lib.ble") {
		t.Fatalf("export menu omitted the library copy: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if err := tt.Click("Shape"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Browser"); err != nil {
		t.Fatal(err)
	}
	if len(a.cv.Doc.Children) != 1 || a.cv.Doc.Children[0].Type != "browser" {
		t.Fatal("document action did not insert a real browser node")
	}
	if err := tt.Click("Undo"); err != nil {
		t.Fatal(err)
	}
	if a.cv.Doc.NodeCount() != 0 {
		t.Fatal("document action must remain undoable")
	}
}

func TestEditorChromeAppearance(t *testing.T) {
	_, tt := newChromeTester(t, 1440, 900)
	dark := tt.Image().RGBAAt(600, 4)
	// Settings has the system follow the preference, and the window follows the system.
	appPrefs.Appearance = "light"
	tt.SetDark(false)
	light := tt.Image().RGBAAt(600, 4)
	if dark == light {
		t.Fatal("appearance preference did not change the editor chrome")
	}
	appPrefs.Appearance = "system"
	tt.SetDark(true)
	if got := tt.Image().RGBAAt(600, 4); got != dark {
		t.Fatalf("system dark preference was ignored: %v != %v", got, dark)
	}
}

func TestEditorChromeRenderedArtifacts(t *testing.T) {
	dir := os.Getenv("BLUELINE_UI_ARTIFACT_DIR")
	if dir == "" {
		t.Skip("set BLUELINE_UI_ARTIFACT_DIR to capture rendered editor views")
	}
	a, tt := newChromeTester(t, 1440, 900)
	save := func(name string) {
		t.Helper()
		f, err := os.Create(filepath.Join(dir, name+".png")) //nolint:gosec // G703: artifact file under the test's env dir
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = f.Close() }()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	save("editor-layers-dark")
	if err := tt.Click("Assets"); err != nil {
		t.Fatal(err)
	}
	save("editor-assets-dark")
	if err := tt.Click("Agent"); err != nil {
		t.Fatal(err)
	}
	a.agent.setProviders([]agent.Provider{{Name: "OpenCode · ACP"}, {Name: "Codex · GPT-6.1-sol"}}, nil)
	settle(tt)
	save("editor-agent-dark")
	if err := tt.Click("Assets"); err != nil {
		t.Fatal(err)
	}
	appPrefs.Appearance = "light"
	tt.SetDark(false)
	save("editor-assets-light")
	appPrefs.Appearance = "dark"
	tt.SetDark(true)
	tt.Resize(960, 620)
	save("editor-minimum-dark")
	tt.Resize(1440, 900)
	a.sidebarTab = "Layers"
	a.cv.Doc.AddChild(nil, ble.NewNode("frame", "frame", map[string]any{"name": "Desktop", "x": 0., "y": 0., "width": 420., "height": 260., "fill": "#FFFFFF"}))
	a.cv.InvalidateLayout()
	a.cv.Sel = []string{"frame"}
	settle(tt)
	save("editor-inspector-dark")
}

func TestPanelEdgesResizeWithinBoundsAndPersist(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	_, tt := newChromeTester(t, 1440, 900)
	settle(tt)
	drag := func(label string, dx float32) {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("%s is missing", label)
		}
		x, y := r.X+r.W/2, r.Y+r.H/2
		tt.Press(pt(x, y), 0)
		tt.MoveTo(pt(x+dx/2, y))
		tt.MoveTo(pt(x+dx, y))
		tt.Release(pt(x+dx, y))
		settle(tt)
	}
	before, _ := tt.Find("Resize left sidebar")
	drag("Resize left sidebar", 60)
	if after, _ := tt.Find("Resize left sidebar"); after.X != before.X+60 {
		t.Fatalf("sidebar edge moved from %v to %v, want +60", before.X, after.X)
	}
	if got := appPrefs.SidebarWidth; got != sidebarSize.def+60 {
		t.Fatalf("sidebar width = %v, want %v", got, sidebarSize.def+60)
	}
	drag("Resize left sidebar", -1000)
	if got := appPrefs.SidebarWidth; got != sidebarSize.min {
		t.Fatalf("sidebar width = %v, want the minimum %v", got, sidebarSize.min)
	}
	drag("Resize inspector", -50)
	if got := appPrefs.InspectorWidth; got != inspectorSize.def+50 {
		t.Fatalf("inspector width = %v, want %v", got, inspectorSize.def+50)
	}
	drag("Resize inspector", -2000)
	if got := appPrefs.InspectorWidth; got != inspectorSize.max {
		t.Fatalf("inspector width = %v, want the maximum %v", got, inspectorSize.max)
	}
	wantSidebar, wantInspector := appPrefs.SidebarWidth, appPrefs.InspectorWidth
	appPrefs.SidebarWidth, appPrefs.InspectorWidth = 0, 0
	loadPrefs()
	if appPrefs.SidebarWidth != wantSidebar || appPrefs.InspectorWidth != wantInspector {
		t.Fatalf("reloaded widths = %v, %v; want %v, %v", appPrefs.SidebarWidth, appPrefs.InspectorWidth, wantSidebar, wantInspector)
	}
}

func pt(x, y float32) ui.Point { return ui.Point{X: x, Y: y} }

// newTester shows view in the root the real window gives it, which tells the
// views of the editor's state after each input.
func newTester(view func(), width, height float32) *ui.Tester {
	return ui.NewTester(inWindow(view), width, height)
}

// settle runs a frame after the test changed the editor's state outside any
// input, which the code that does so outside input announces with changed.
func settle(tt *ui.Tester) {
	changed()
	tt.Frame()
}
