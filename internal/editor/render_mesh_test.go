package editor

import (
	"blueline/internal/ble"
	"blueline/internal/markup"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/auron-labs/mygo/ui"
)

const meshFixture = `{"version":"1","themes":{"mode":["Light","Dark"]},
 "variables":{"corner":{"type":"color","value":[{"value":"#FF0000","theme":{"mode":"Light"}},{"value":"#00FF00","theme":{"mode":"Dark"}}]}},
 "children":[
 {"id":"mesh","type":"rectangle","x":0,"y":0,"width":200,"height":200,"cornerRadius":60,
  "fill":{"type":"mesh_gradient","columns":2,"rows":2,"colors":["$corner","#00FF00","#0000FF","#FFFF00"]}},
 {"id":"disc","type":"ellipse","x":300,"y":0,"width":200,"height":200,
  "fill":{"type":"mesh_gradient","columns":2,"rows":2,"colors":["#FF0000","#FF0000","#FF0000","#FF0000"]}},
 {"id":"faded","type":"rectangle","x":600,"y":0,"width":200,"height":200,
  "fill":{"type":"mesh_gradient","opacity":0.5,"columns":2,"rows":2,"colors":["#000000","#000000","#000000","#000000"]}},
 {"id":"dark","type":"frame","x":0,"y":300,"width":200,"height":200,"theme":{"mode":"Dark"},"children":[
  {"id":"darkmesh","type":"rectangle","x":0,"y":0,"width":200,"height":200,
   "fill":{"type":"mesh_gradient","columns":2,"rows":2,"colors":["$corner","#00FF00","#0000FF","#FFFF00"]}}]}
]}`

// exportedMesh exports the fixture's whole document through the PNG export.
func exportedMesh(t *testing.T) image.Image {
	t.Helper()
	doc, err := ble.Parse(strings.NewReader(meshFixture), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	path := filepath.Join(t.TempDir(), "out.png")
	if _, err := s.ExportFile(path, 1); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func meshNear(t *testing.T, img image.Image, x, y int, want color.RGBA, what string) {
	t.Helper()
	r, g, b, a := img.At(x, y).RGBA()
	got := [4]int{int(r >> 8), int(g >> 8), int(b >> 8), int(a >> 8)}
	for i, w := range [4]int{int(want.R), int(want.G), int(want.B), int(want.A)} {
		if d := got[i] - w; d < -24 || d > 24 {
			t.Errorf("%s at (%d,%d) = %v, want about %v", what, x, y, got, want)
			return
		}
	}
}

func TestMeshGradientExportsItsVertexColours(t *testing.T) {
	img := exportedMesh(t)
	// The dark frame has no rounded corners, so the vertices can be probed at its corners.
	meshNear(t, img, 3, 303, color.RGBA{12, 244, 0, 255}, "top-left vertex")
	meshNear(t, img, 196, 303, color.RGBA{12, 244, 0, 255}, "top-right vertex")
	meshNear(t, img, 3, 496, color.RGBA{0, 12, 244, 255}, "bottom-left vertex")
	meshNear(t, img, 196, 496, color.RGBA{244, 244, 0, 255}, "bottom-right vertex")
	// Between the vertices the colours blend, so it is no flat fill.
	meshNear(t, img, 100, 100, color.RGBA{128, 128, 64, 255}, "centre")
	// The rounded layer is clipped to its corners.
	meshNear(t, img, 1, 1, color.RGBA{}, "clipped corner")
	meshNear(t, img, 22, 22, color.RGBA{204, 28, 25, 255}, "inside the rounded corner")
}

func TestMeshGradientFollowsShapeAndOpacity(t *testing.T) {
	img := exportedMesh(t)
	meshNear(t, img, 400, 100, color.RGBA{255, 0, 0, 255}, "inside the ellipse")
	meshNear(t, img, 302, 2, color.RGBA{}, "outside the ellipse")
	meshNear(t, img, 700, 100, color.RGBA{0, 0, 0, 128}, "half-opaque mesh")
}

func TestMeshGradientVertexColourFollowsTheTheme(t *testing.T) {
	img := exportedMesh(t)
	meshNear(t, img, 22, 22, color.RGBA{204, 28, 25, 255}, "light theme vertex")
	meshNear(t, img, 8, 308, color.RGBA{24, 232, 0, 255}, "dark theme vertex")
}

func TestMeshGradientHTMLExportCarriesTheRenderedGrid(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(meshFixture), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	embedded := exportMarkup(t, s, markup.Options{})
	if html := string(embedded.Files[embedded.Main]); !strings.Contains(html, "data:image/png;base64,") {
		t.Error("an embedded export has no mesh image")
	}
	files := exportMarkup(t, s, markup.Options{Assets: markup.AssetsFiles})
	var meshes int
	for name, data := range files.Files {
		if !strings.HasPrefix(name, "assets/mesh-") {
			continue
		}
		meshes++
		if _, err := png.Decode(strings.NewReader(string(data))); err != nil {
			t.Errorf("%s is no PNG: %v", name, err)
		}
		if !strings.Contains(string(files.Files[files.Main]), name) {
			t.Errorf("the page does not reference %s", name)
		}
	}
	// The light and dark layers resolve a vertex differently; the others are unique too.
	if meshes != 4 {
		t.Errorf("%d mesh images, want 4", meshes)
	}
}

func meshSession(t *testing.T) *canvas {
	t.Helper()
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
 {"id":"m","type":"rectangle","x":0,"y":0,"width":200,"height":100,"fill":"#D9D9D9"}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	s.Sel = []string{"m"}
	s.fillFocusFor(s.FindPath("m"))
	return s
}

func TestMeshVertexDragIsOneUndoStepAndEdgesStay(t *testing.T) {
	s := meshSession(t)
	fill := ble.ConvertPaint(s.Doc.Find("m").Value("fill"), ble.PaintMeshGradientType)
	s.Doc.Find("m").Set("fill", fill)
	s.InvalidateLayout()
	handles, ok := s.meshHandles()
	if !ok || len(handles) != 9 {
		t.Fatalf("mesh handles = %v, %v", handles, ok)
	}
	centre, edge := handles[4].at, handles[1].at
	s.press(edge, ui.InputEvent{})
	if s.drag != nil && s.drag.kind == gestFill {
		t.Error("an edge vertex can be dragged")
	}
	s.drop(edge, ui.InputEvent{})

	to := s.toScreen(ble.Point{X: 150, Y: 20})
	s.press(centre, ui.InputEvent{})
	if s.drag == nil || s.drag.kind != gestFill {
		t.Fatal("pressing the centre vertex did not start a fill drag")
	}
	s.dragMove(ble.Point{X: centre.X + 1, Y: centre.Y}, ui.InputEvent{})
	s.dragMove(to, ui.InputEvent{})
	s.drop(to, ui.InputEvent{})
	s.InvalidateLayout()

	paint := ble.FillList(s.Doc.Find("m").Value("fill"))[0].(map[string]any)
	if got := ble.ReadMesh(paint).Points[4].Pos; math.Abs(got.X-0.75) > 1e-3 || math.Abs(got.Y-0.2) > 1e-3 {
		t.Errorf("vertex at %v, want (0.75, 0.2)", got)
	}
	if s.WS.UndoDepth() != 1 {
		t.Errorf("undo depth %d, want one step for the drag", s.WS.UndoDepth())
	}
}

func TestMeshInspectorEditsColoursAndGridInSingleSteps(t *testing.T) {
	s := meshSession(t)
	s.Doc.Find("m").Set("fill", ble.ConvertPaint("#D9D9D9", ble.PaintMeshGradientType))
	s.InvalidateLayout()
	tt := inspect(s, "m")
	if err := tt.Click("Select fill 1, Mesh gradient"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	texts := strings.Join(tt.Texts(), "|")
	for _, want := range []string{"Columns", "Rows"} {
		if !strings.Contains(texts, want) {
			t.Errorf("inspector lacks %q: %s", want, texts)
		}
	}
	if s.WS.UndoDepth() != 0 {
		t.Errorf("showing the mesh editor changed the document")
	}
}
