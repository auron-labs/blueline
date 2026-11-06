package editor

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"penpoc/internal/benchdoc"
	"penpoc/internal/pen"
)

// editorBenchKinds are the large documents the editor benchmarks run against.
// editID names a text layer the edit benchmark rewrites.
var editorBenchKinds = []struct {
	name     string
	generate func(dir string) (benchdoc.Paths, error)
	editID   string
}{
	{"multi-screen", benchdoc.MultiScreen, "s0-hd-title"},
	{"image-heavy", benchdoc.ImageHeavy, "b0-r0-c0-cap"},
}

// benchViewport is a typical window canvas, painted at 1x.
const (
	benchViewportW = 1440
	benchViewportH = 900
)

// benchSession is a generated document opened in a session with a refreshed layout.
type benchSession struct {
	*session
	open func() *session
}

// forEachEditorKind runs fn as one sub-benchmark per document kind with a
// refreshed session and the deterministic text measurer installed.
func forEachEditorKind(b *testing.B, fn func(b *testing.B, bs benchSession, editID string)) {
	prev := pen.TextMeasure
	pen.TextMeasure = pen.EstimateMeasurer{}
	b.Cleanup(func() { pen.TextMeasure = prev })
	for _, k := range editorBenchKinds {
		b.Run(k.name, func(b *testing.B) {
			dir := b.TempDir()
			paths, err := k.generate(dir)
			if err != nil {
				b.Fatal(err)
			}
			data, err := os.ReadFile(paths.Design)
			if err != nil {
				b.Fatal(err)
			}
			open := func() *session {
				doc, err := pen.Parse(strings.NewReader(string(data)), filepath.Dir(paths.Design))
				if err != nil {
					b.Fatal(err)
				}
				s := newSession(doc)
				s.refresh()
				return s
			}
			s := open()
			b.ReportAllocs()
			b.ResetTimer()
			fn(b, benchSession{session: s, open: open}, k.editID)
		})
	}
}

// BenchmarkRender paints the whole document at 1x through the export path,
// with images already decoded, and reports the heap the opened and fully
// painted session keeps alive (document, layout and decoded images).
func BenchmarkRender(b *testing.B) {
	forEachEditorKind(b, func(b *testing.B, bs benchSession, _ string) {
		box := bs.documentBox()
		bs.renderRegion(box, 1) // decode images once
		b.ResetTimer()
		for b.Loop() {
			bs.renderRegion(box, 1)
		}
		b.StopTimer()
		b.ReportMetric(box.W*box.H/1e6, "megapixels")
		b.ReportMetric(benchdoc.RetainedHeapMB(func() any {
			s := bs.open()
			s.renderRegion(s.documentBox(), 1)
			return s
		}), "heap-MB")
		runtime.KeepAlive(bs) // keep the baseline session out of the measured delta
	})
}

// BenchmarkRenderViewport paints one window-sized region at 1x, the cost of
// a canvas frame at that size.
func BenchmarkRenderViewport(b *testing.B) {
	forEachEditorKind(b, func(b *testing.B, bs benchSession, _ string) {
		box := pen.Rect{X: 0, Y: 0, W: benchViewportW, H: benchViewportH}
		bs.renderRegion(box, 1)
		b.ResetTimer()
		for b.Loop() {
			bs.renderRegion(box, 1)
		}
	})
}

// BenchmarkImageDecode decodes every image fill into a cold cache.
func BenchmarkImageDecode(b *testing.B) {
	forEachEditorKind(b, func(b *testing.B, bs benchSession, _ string) {
		var urls []string
		bs.doc.EachNode(func(n *pen.Node) bool {
			if m, ok := n.Props["fill"].(map[string]any); ok && m["type"] == "image" {
				urls = append(urls, m["url"].(string))
			}
			return true
		})
		if len(urls) == 0 {
			b.Skip("document has no image fills")
		}
		b.ReportMetric(float64(len(urls)), "fills")
		b.ResetTimer()
		for b.Loop() {
			cache := NewImageCache()
			for _, u := range urls {
				if cache.Get(bs.doc, u) == nil {
					b.Fatalf("image %s did not decode", u)
				}
			}
		}
	})
}

// BenchmarkRefresh recomputes the expanded tree and layout boxes.
func BenchmarkRefresh(b *testing.B) {
	forEachEditorKind(b, func(b *testing.B, bs benchSession, _ string) {
		for b.Loop() {
			bs.refresh()
		}
	})
}

// BenchmarkEditRefresh is the per-edit cost an agent or the inspector incurs:
// one validated, undoable property edit followed by a refresh.
func BenchmarkEditRefresh(b *testing.B) {
	forEachEditorKind(b, func(b *testing.B, bs benchSession, editID string) {
		node := bs.doc.Find(editID)
		if node == nil {
			b.Fatalf("no layer %q", editID)
		}
		contents := [2]string{"Edited A", "Edited B"}
		for i := 0; b.Loop(); i++ {
			if err := bs.ws.SetProp(node, "content", contents[i%2], "Edit text"); err != nil {
				b.Fatal(err)
			}
			bs.refresh()
		}
	})
}
