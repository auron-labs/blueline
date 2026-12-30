package editor

import (
	"blueline/internal/agent"
	"blueline/internal/ble"
	"blueline/internal/session"
	"blueline/internal/testsupport/benchdoc"
	"bytes"
	"crypto/sha256"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
	"weak"
)

func newBenchEditor(tb testing.TB) *editorApp {
	tb.Helper()
	return newBenchEditorOn(tb, benchdoc.MultiScreen)
}

// newBenchEditorOn is an editor with the design generate writes open.
func newBenchEditorOn(tb testing.TB, generate func(dir string) (benchdoc.Paths, error)) *editorApp {
	tb.Helper()
	paths, err := generate(tb.TempDir())
	if err != nil {
		tb.Fatal(err)
	}
	data, err := os.ReadFile(paths.Design)
	if err != nil {
		tb.Fatal(err)
	}
	doc, err := ble.Parse(strings.NewReader(string(data)), filepath.Dir(paths.Design))
	if err != nil {
		tb.Fatal(err)
	}
	s := newCanvas(doc)
	return &editorApp{doc: &stubDocument{}, cv: s}
}

// BenchmarkViewFrame builds, lays out and paints the whole editor window once
// per canvas wheel step on a large document.
func BenchmarkViewFrame(b *testing.B) {
	a := newBenchEditor(b)
	tt := newTester(a.view, 1440, 900)
	settle(tt)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; b.Loop(); i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Wheel(pt(800, 400), 0, float32(10+i%2), false, 0)
	}
}

func TestCanvasRelayoutsOnlyWhenDocumentChanges(t *testing.T) {
	a := newBenchEditor(t)
	tt := newTester(a.view, 1440, 900)
	settle(tt)
	layers := func() int { return a.cv.layout().Boxes.Len() }
	laid := a.cv.layout()
	tt.Wheel(pt(800, 400), 0, 10, false, 0)
	if a.cv.layout() != laid {
		t.Fatal("panning laid the document out again")
	}
	n := layers()
	title := a.cv.FindPath("s0/s0-hd/s0-hd-title")
	if title == nil {
		t.Fatal("fixture title not found")
	}
	before := a.cv.layout().Boxes.At(title)
	a.cv.setProp(title, "fontSize", 48.)
	settle(tt)
	if after := a.cv.layout().Boxes.At(a.cv.FindPath("s0/s0-hd/s0-hd-title")); after == before || layers() != n {
		t.Fatalf("edit without refresh not laid out: before %+v after %+v", before, after)
	}
}

// A closed document must not stay reachable from the tool host's session map
// or from the package-level revision its window's views follow.
func TestClosedDocumentIsReleased(t *testing.T) {
	var docRef weak.Pointer[ble.Document]
	func() {
		a := newBenchEditor(t)
		docRef = weak.Make(a.cv.Doc)
		host := newTestHost(map[string]*session.Session{})
		host.RegisterSession("", "/tmp/large.ble", a.cv.Session)
		tt := newTester(a.view, 1440, 900)
		tt.Frame()
		tt.Wheel(pt(800, 400), 0, 10, false, 0)
		host.UnregisterSession("/tmp/large.ble", a.cv.Session)
		// The window's views follow the editor's global revision until it closes.
		tt.Close()
	}()
	for range 5 {
		runtime.GC()
	}
	if docRef.Value() != nil {
		t.Fatal("document is still reachable after its session was dropped")
	}
}

// benchScreenCentre is the window point at the centre of the first screen.
func benchScreenCentre(tb testing.TB, a *editorApp) (float32, float32) {
	tb.Helper()
	e := a.cv.FindPath("s0")
	if e == nil {
		tb.Fatal("fixture screen not found")
	}
	r := a.cv.scrRect(a.cv.layout().Boxes.At(e))
	return r.X + r.W/2 + 360, r.Y + r.H/2 + 88
}

// BenchmarkDragFrame moves a screen of a large document one pointer step per
// frame, as dragging it on the canvas does.
func BenchmarkDragFrame(b *testing.B) {
	a := newBenchEditor(b)
	tt := newTester(a.view, 1440, 900)
	tt.Frame()
	x, y := benchScreenCentre(b, a)
	tt.Press(pt(x, y), 0)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; b.Loop(); i++ {
		tt.Advance(16 * time.Millisecond)
		tt.MoveTo(pt(x+float32(i%40), y+float32(i%40)))
	}
	b.StopTimer()
	tt.Release(pt(x, y))
}

// BenchmarkInspectorTyping types one character per frame into the selected
// screen's Name field in the inspector.
func BenchmarkInspectorTyping(b *testing.B) {
	a := newBenchEditor(b)
	tt := newTester(a.view, 1440, 900)
	tt.Frame()
	a.cv.Sel = []string{"s0"}
	tt.Frame()
	// The label is not the field: click into the text beside it.
	r, ok := tt.Find("Name")
	if !ok {
		b.Fatal("no Name field")
	}
	tt.ClickAt(pt(r.X+r.W+60, r.Y+r.H/2))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		tt.Advance(16 * time.Millisecond)
		tt.Type("a")
	}
	b.StopTimer()
	if name := a.cv.Doc.Find("s0").Name(); !strings.HasSuffix(name, "aaa") {
		b.Fatalf("typing did not rename the screen: %q", name)
	}
}

// BenchmarkAutosave runs the parts of one autosave of the multi-screen design
// that serialize it: the snapshot, the write, mygo's check for an edit made
// during the write, the saved version and image pruning.
func BenchmarkAutosave(b *testing.B) {
	a := newBenchEditor(b)
	ws := a.cv.WS
	a.cv.sh.designs.trackCommittedText(ws)
	layer := ws.Doc.Children[0]
	n := 0
	edit := func() {
		n++
		if err := ws.EditSimple("edit", func(*ble.Document) { layer.Set("opacity", 0.5+float64(n%2)/10) }); err != nil {
			b.Fatal(err)
		}
	}
	write := func(d *ble.Document) {
		if err := d.Write(io.Discard); err != nil {
			b.Fatal(err)
		}
	}
	b.Run("Snapshot", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			a.cv.sh.designs.sealedSnapshot(ws.Doc)
		}
	})
	snap := a.cv.sh.designs.sealedSnapshot(ws.Doc)
	b.Run("Write", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			write(snap)
		}
	})
	b.Run("Equal", func(b *testing.B) {
		edit()
		b.ReportAllocs()
		for b.Loop() {
			a.cv.sh.designs.documentsEqual(ws.Doc, snap)
		}
	})
	b.Run("VersionAndPrune", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			for range 2 { // recordDocumentVersion and pruneImages
				if _, err := a.cv.sh.designs.designBytes(ws.Doc); err != nil {
					b.Fatal(err)
				}
			}
		}
	})
	b.Run("Cycle", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			s := a.cv.sh.designs.sealedSnapshot(ws.Doc)
			write(s)
			b.StopTimer()
			edit()
			b.StartTimer()
			a.cv.sh.designs.documentsEqual(ws.Doc, s)
			for range 2 {
				if _, err := a.cv.sh.designs.designBytes(ws.Doc); err != nil {
					b.Fatal(err)
				}
			}
		}
	})
}

// BenchmarkUndoHistory measures what keeping the undo history on disk adds to
// a save and to opening, with 500 steps, on the multi-screen design.
func BenchmarkUndoHistory(b *testing.B) {
	b.Setenv("XDG_CONFIG_HOME", b.TempDir())
	a := newBenchEditor(b)
	ws := a.cv.WS
	a.cv.sh.designs.trackCommittedText(ws)
	path := filepath.Join(b.TempDir(), "Bench.ble")
	layer := ws.Doc.Children[0]
	n := 0
	edit := func() {
		n++
		if err := ws.EditSimple("edit", func(*ble.Document) { layer.Set("opacity", 0.1+float64(n%8)/10) }); err != nil {
			b.Fatal(err)
		}
	}
	for range 500 {
		edit()
	}
	save := func(b *testing.B) {
		b.Helper()
		b.StopTimer()
		edit()
		b.StartTimer()
		if err := writeDesign(io.Discard, a.cv.sh.designs.sealedSnapshot(ws.Doc)); err != nil {
			b.Fatal(err)
		}
	}
	b.Run("SaveWithoutHistory", func(b *testing.B) {
		a.cv.sh.designs.paths.Delete(ws)
		for b.Loop() {
			save(b)
		}
	})
	b.Run("SaveWithHistory", func(b *testing.B) {
		a.cv.sh.designs.paths.Store(ws, path)
		for b.Loop() {
			save(b)
		}
	})
	b.Run("Snapshot", func(b *testing.B) {
		for b.Loop() {
			a.cv.sh.designs.sealedSnapshot(ws.Doc)
		}
	})
	b.Run("Open", func(b *testing.B) {
		text := ws.Commit()
		sum := sha256.Sum256(text)
		snap := a.cv.sh.designs.sealedSnapshot(ws.Doc)
		if err := writeDesign(io.Discard, snap); err != nil {
			b.Fatal(err)
		}
		for b.Loop() {
			b.StopTimer()
			doc, err := ble.Parse(bytes.NewReader(text), ws.Doc.Dir())
			if err != nil {
				b.Fatal(err)
			}
			opened := ble.NewWorkspace(doc)
			doc.SetSourceSum(sum)
			b.StartTimer()
			loadUndoHistory(opened, path)
			if opened.UndoDepth() != 500 {
				b.Fatalf("loaded %d steps, want 500", opened.UndoDepth())
			}
		}
	})
}

// BenchmarkHoverFrame moves the pointer across the canvas of a large
// document without a button down, one step per frame, as moving the mouse
// over the designs does.
func BenchmarkHoverFrame(b *testing.B) {
	a := newBenchEditor(b)
	tt := newTester(a.view, 1440, 900)
	tt.Frame()
	x, y := benchScreenCentre(b, a)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; b.Loop(); i++ {
		tt.Advance(16 * time.Millisecond)
		tt.MoveTo(pt(x+float32(i%200), y+float32(i%150)))
	}
}

// BenchmarkSelectFrame clicks one screen of a large document and then
// another, each click selecting it.
func BenchmarkSelectFrame(b *testing.B) {
	a := newBenchEditor(b)
	tt := newTester(a.view, 1440, 900)
	tt.Frame()
	x, y := benchScreenCentre(b, a)
	// The next screen in the row.
	next := a.cv.scrRect(a.cv.layout().Boxes.At(a.cv.FindPath("s1")))
	nx := next.X + next.W/2 + x - a.cv.scrRect(a.cv.layout().Boxes.At(a.cv.FindPath("s0"))).X - a.cv.scrRect(a.cv.layout().Boxes.At(a.cv.FindPath("s0"))).W/2
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; b.Loop(); i++ {
		tt.Advance(time.Second)
		if i%2 == 0 {
			tt.ClickAt(pt(x, y))
		} else {
			tt.ClickAt(pt(nx, y))
		}
	}
	b.StopTimer()
	if len(a.cv.Sel) != 1 || !strings.HasPrefix(a.cv.Sel[0], "s") {
		b.Fatalf("clicking did not select a screen: %v", a.cv.Sel)
	}
}

// BenchmarkZoomFrame pinch-zooms the canvas of a large document in and out by
// a step per frame, which paints the visible document anew every frame: at
// about 100% on the first screen, and with the whole document in view, as
// the editor opens it.
func BenchmarkZoomFrame(b *testing.B) {
	for _, fit := range []bool{false, true} {
		name := "actual"
		if fit {
			name = "fit-all"
		}
		b.Run(name, func(b *testing.B) {
			a := newBenchEditor(b)
			tt := newTester(a.view, 1440, 900)
			tt.Frame()
			if !fit {
				first := a.cv.layout().Boxes.At(a.cv.FindPath("s0"))
				a.cv.zoomAt(a.cv.toScreen(ble.Point{X: first.X + first.W/2, Y: first.Y + 300}), 1/a.cv.zoom)
				tt.Frame()
			}
			x, y := benchScreenCentre(b, a)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; b.Loop(); i++ {
				tt.Advance(16 * time.Millisecond)
				if i%2 == 0 {
					tt.Pinch(pt(x, y), 1.05)
				} else {
					tt.Pinch(pt(x, y), 1/1.05)
				}
			}
		})
	}
}

// BenchmarkLiveTurnStream streams one piece of text per frame into a running
// turn that has made 500 calls, with the agent tab showing it.
func BenchmarkLiveTurnStream(b *testing.B) {
	a := newBenchEditor(b)
	p := a.panel()
	p.running, p.turn.Started = true, time.Now()
	for i := range 500 {
		id := strconv.Itoa(i)
		p.turn.Apply(agent.Event{Call: &agent.Call{ID: id, Name: "execute", Status: agent.ToolRunning}}, time.Now())
		p.turn.Apply(agent.Event{Call: &agent.Call{ID: id, Status: agent.ToolDone}}, time.Now())
		p.turn.Apply(agent.Event{Text: "Laid out the next screen. ", NewMessage: true}, time.Now())
	}
	tt := newTester(a.view, 1440, 900)
	defer tt.Close()
	settle(tt)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		tt.Advance(16 * time.Millisecond)
		update(nil, func() { p.turn.Apply(agent.Event{Text: "more "}, time.Now()) })
		tt.Frame()
	}
}
