package editor

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"weak"

	"penpoc/internal/benchdoc"
	"penpoc/internal/pen"

	"github.com/egoist/mygo/ui"
)

// newBenchEditor opens a generated multi-screen document in a full editor view.
func newBenchEditor(tb testing.TB) *editorApp {
	tb.Helper()
	prev := pen.TextMeasure
	pen.TextMeasure = pen.EstimateMeasurer{}
	tb.Cleanup(func() { pen.TextMeasure = prev })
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
	doc, err := pen.Parse(strings.NewReader(string(data)), filepath.Dir(paths.Design))
	if err != nil {
		tb.Fatal(err)
	}
	s := newSession(doc)
	s.refresh()
	return &editorApp{doc: &harnessDocument{}, sess: s}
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
	layers := func() int { return len(a.sess.boxes) }
	boxes := a.sess.boxes
	tt.Wheel(800, 400, 0, 10)
	if reflect.ValueOf(a.sess.boxes).Pointer() != reflect.ValueOf(boxes).Pointer() {
		t.Fatal("panning laid the document out again")
	}
	n := layers()
	title := a.sess.findPath("s0/s0-hd/s0-hd-title")
	if title == nil {
		t.Fatal("fixture title not found")
	}
	before := a.sess.boxes[title]
	a.sess.setProp(title, "fontSize", 48.)
	tt.Frame()
	if after := a.sess.boxes[a.sess.findPath("s0/s0-hd/s0-hd-title")]; after == before || layers() != n {
		t.Fatalf("edit without refresh not laid out: before %+v after %+v", before, after)
	}
}

// A closed document must not stay reachable from package-level state: the
// tool host's session map, the window registry or the paint-time text
// measurer.
func TestClosedDocumentIsReleased(t *testing.T) {
	var docRef weak.Pointer[pen.Document]
	func() {
		a := newBenchEditor(t)
		docRef = weak.Make(a.sess.doc)
		host := &toolHost{sessions: map[string]*session{}}
		host.registerSession("", "/tmp/large.pen", a.sess)
		tt := ui.NewTester(a.view, 1440, 900)
		tt.Frame()
		tt.Wheel(800, 400, 0, 10)
		host.unregisterSession("/tmp/large.pen", a.sess)
	}()
	releaseCanvasMeasurer()
	for range 5 {
		runtime.GC()
	}
	if docRef.Value() != nil {
		t.Fatal("document is still reachable after its session was dropped")
	}
}
