package editor

import (
	"maquette/internal/benchdoc"
	"maquette/internal/mqt"
	"maquette/internal/render"
	"maquette/internal/session"
	"os"
	"path/filepath"
	"strings"
	"testing"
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

type benchSession struct {
	*session.Session
	open func() *session.Session
}

// forEachEditorKind runs fn as one sub-benchmark per document kind with a
// refreshed session and the deterministic text measurer installed.
func forEachEditorKind(b *testing.B, fn func(b *testing.B, bs benchSession, editID string)) {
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
			open := func() *session.Session {
				doc, err := mqt.Parse(strings.NewReader(string(data)), filepath.Dir(paths.Design))
				if err != nil {
					b.Fatal(err)
				}
				s := session.New(doc)
				return s
			}
			s := open()
			b.ReportAllocs()
			b.ResetTimer()
			fn(b, benchSession{Session: s, open: open}, k.editID)
		})
	}
}

func BenchmarkImageDecode(b *testing.B) {
	forEachEditorKind(b, func(b *testing.B, bs benchSession, _ string) {
		var urls []string
		bs.Doc.EachNode(func(n *mqt.Node) bool {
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
			cache := render.NewImageCache()
			for _, u := range urls {
				if cache.Get(bs.Doc, u) == nil {
					b.Fatalf("image %s did not decode", u)
				}
			}
		}
	})
}

func BenchmarkRefresh(b *testing.B) {
	forEachEditorKind(b, func(b *testing.B, bs benchSession, _ string) {
		for b.Loop() {
			bs.InvalidateLayout()
		}
	})
}

// BenchmarkEditRefresh is the per-edit cost an agent or the inspector incurs:
// one validated, undoable property edit followed by a refresh.
func BenchmarkEditRefresh(b *testing.B) {
	forEachEditorKind(b, func(b *testing.B, bs benchSession, editID string) {
		node := bs.Doc.Find(editID)
		if node == nil {
			b.Fatalf("no layer %q", editID)
		}
		contents := [2]string{"Edited A", "Edited B"}
		for i := 0; b.Loop(); i++ {
			if err := bs.WS.EditSimple("Edit text", func(*mqt.Document) { node.Set("content", contents[i%2]) }); err != nil {
				b.Fatal(err)
			}
			bs.InvalidateLayout()
		}
	})
}
