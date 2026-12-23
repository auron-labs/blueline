package ble

import (
	"blueline/internal/testsupport/benchdoc"
	"bytes"
	"os"
	"strings"
	"testing"
)

var benchKinds = []struct {
	name     string
	generate func(dir string) (benchdoc.Paths, error)
}{
	{"multi-screen", benchdoc.MultiScreen},
	{"image-heavy", benchdoc.ImageHeavy},
}

type benchSource struct {
	dir  string
	data []byte
}

func newBenchSource(b *testing.B, generate func(string) (benchdoc.Paths, error)) benchSource {
	b.Helper()
	dir := b.TempDir()
	paths, err := generate(dir)
	if err != nil {
		b.Fatal(err)
	}
	data, err := os.ReadFile(paths.Design)
	if err != nil {
		b.Fatal(err)
	}
	return benchSource{dir: dir, data: data}
}

func (s benchSource) parse(b *testing.B) *Document {
	b.Helper()
	d, err := Parse(bytes.NewReader(s.data), s.dir)
	if err != nil {
		b.Fatal(err)
	}
	return d
}

func forEachKind(b *testing.B, fn func(b *testing.B, d *Document, src benchSource)) {
	for _, k := range benchKinds {
		b.Run(k.name, func(b *testing.B) {
			src := newBenchSource(b, k.generate)
			d := src.parse(b)
			b.ReportAllocs()
			b.ResetTimer()
			fn(b, d, src)
		})
	}
}

func BenchmarkLoad(b *testing.B) {
	forEachKind(b, func(b *testing.B, d *Document, src benchSource) {
		for b.Loop() {
			src.parse(b)
		}
		b.StopTimer()
		b.ReportMetric(float64(d.NodeCount()), "nodes")
		b.ReportMetric(float64(len(src.data))/(1<<20), "file-MB")
		b.ReportMetric(benchdoc.RetainedHeapMB(func() any { return src.parse(b) }), "heap-MB")
	})
}

func BenchmarkSave(b *testing.B) {
	forEachKind(b, func(b *testing.B, d *Document, _ benchSource) {
		for b.Loop() {
			if _, err := d.Bytes(); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkLayout(b *testing.B) {
	forEachKind(b, func(b *testing.B, d *Document, _ benchSource) {
		for b.Loop() {
			d.Layout(EstimateMeasurer{})
		}
	})
}

func BenchmarkResolveReferences(b *testing.B) {
	forEachKind(b, func(b *testing.B, d *Document, _ benchSource) {
		var refs, bound []*Node
		d.EachNode(func(n *Node) bool {
			if n.Type == "ref" {
				refs = append(refs, n)
			}
			for _, v := range n.Props() {
				if s, ok := v.(string); ok && strings.HasPrefix(s, "$") {
					bound = append(bound, n)
					break
				}
			}
			return true
		})
		if len(refs) == 0 {
			b.Skip("document has no instances")
		}
		b.Run("validate", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if err := d.Validate(); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run("expand", func(b *testing.B) {
			b.ReportAllocs()
			b.ReportMetric(float64(len(refs)), "refs")
			for b.Loop() {
				for _, r := range refs {
					d.expandRef(r)
				}
			}
		})
		b.Run("tokens", func(b *testing.B) {
			b.ReportAllocs()
			b.ReportMetric(float64(len(bound)), "bound-nodes")
			for b.Loop() {
				for _, n := range bound {
					t := d.NodeTheme(n)
					for _, v := range n.Props() {
						if s, ok := v.(string); ok && strings.HasPrefix(s, "$") {
							_, _ = d.Eval(s, t)
						}
					}
				}
			}
		})
	})
}

// BenchmarkEdit changes one property of one node through Edit.
func BenchmarkEdit(b *testing.B) {
	forEachKind(b, func(b *testing.B, d *Document, _ benchSource) {
		w := NewWorkspace(d)
		var node *Node
		d.EachNode(func(n *Node) bool {
			if n.Type == "rectangle" {
				node = n
				return false
			}
			return true
		})
		if node == nil {
			b.Skip("document has no rectangle")
		}
		for i := 0; b.Loop(); i++ {
			if err := w.EditSimple("Edit", func(*Document) { node.Set("width", float64(10+i%2)) }); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// BenchmarkUndo changes one property of one node, then undoes and redoes it.
func BenchmarkUndo(b *testing.B) {
	forEachKind(b, func(b *testing.B, d *Document, _ benchSource) {
		w := NewWorkspace(d)
		var node *Node
		d.EachNode(func(n *Node) bool {
			if n.Type == "rectangle" {
				node = n
				return false
			}
			return true
		})
		if node == nil {
			b.Skip("document has no rectangle")
		}
		if err := w.EditSimple("Edit", func(*Document) { node.Set("width", 11.0) }); err != nil {
			b.Fatal(err)
		}
		for b.Loop() {
			if !w.Undo() || !w.Redo() {
				b.Fatal("undo or redo failed")
			}
		}
	})
}
