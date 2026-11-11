package editor

import (
	"maquette/internal/benchdoc"
	"maquette/internal/mqt"
	"maquette/internal/session"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"weak"

	"github.com/egoist/mygo/ui"
)

func newBenchEditor(tb testing.TB) *editorApp {
	tb.Helper()
	before := appPrefs
	tb.Cleanup(func() { appPrefs = before })
	paths, err := benchdoc.MultiScreen(tb.TempDir())
	if err != nil {
		tb.Fatal(err)
	}
	data, err := os.ReadFile(paths.Design)
	if err != nil {
		tb.Fatal(err)
	}
	doc, err := mqt.Parse(strings.NewReader(string(data)), filepath.Dir(paths.Design))
	if err != nil {
		tb.Fatal(err)
	}
	s := newCanvas(doc)
	return &editorApp{doc: &harnessDocument{}, cv: s}
}

// BenchmarkViewFrame builds, lays out and paints the whole editor window once
// per canvas wheel step on a large document.
func BenchmarkViewFrame(b *testing.B) {
	a := newBenchEditor(b)
	tt := ui.NewTester(a.view, 1440, 900)
	tt.Frame()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; b.Loop(); i++ {
		tt.Wheel(800, 400, 0, float32(10+i%2))
	}
}

func TestCanvasRelayoutsOnlyWhenDocumentChanges(t *testing.T) {
	a := newBenchEditor(t)
	tt := ui.NewTester(a.view, 1440, 900)
	tt.Frame()
	layers := func() int { return len(a.cv.layout().Boxes) }
	boxes := a.cv.layout().Boxes
	tt.Wheel(800, 400, 0, 10)
	if reflect.ValueOf(a.cv.layout().Boxes).Pointer() != reflect.ValueOf(boxes).Pointer() {
		t.Fatal("panning laid the document out again")
	}
	n := layers()
	title := a.cv.FindPath("s0/s0-hd/s0-hd-title")
	if title == nil {
		t.Fatal("fixture title not found")
	}
	before := a.cv.layout().Boxes[title]
	a.cv.setProp(title, "fontSize", 48.)
	tt.Frame()
	if after := a.cv.layout().Boxes[a.cv.FindPath("s0/s0-hd/s0-hd-title")]; after == before || layers() != n {
		t.Fatalf("edit without refresh not laid out: before %+v after %+v", before, after)
	}
}

// A closed document must not stay reachable from package-level state: the
// tool host's session map or the window registry.
func TestClosedDocumentIsReleased(t *testing.T) {
	var docRef weak.Pointer[mqt.Document]
	func() {
		a := newBenchEditor(t)
		docRef = weak.Make(a.cv.Doc)
		host := newTestHost(map[string]*session.Session{})
		host.RegisterSession("", "/tmp/large.mqt", a.cv.Session)
		tt := ui.NewTester(a.view, 1440, 900)
		tt.Frame()
		tt.Wheel(800, 400, 0, 10)
		host.UnregisterSession("/tmp/large.mqt", a.cv.Session)
	}()
	for range 5 {
		runtime.GC()
	}
	if docRef.Value() != nil {
		t.Fatal("document is still reachable after its session was dropped")
	}
}
