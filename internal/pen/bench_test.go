package pen

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"penpoc/internal/benchdoc"
)

// benchKinds are the large documents the model benchmarks run against.
var benchKinds = []struct {
	name     string
	generate func(dir string) (benchdoc.Paths, error)
}{
	{"multi-screen", benchdoc.MultiScreen},
	{"image-heavy", benchdoc.ImageHeavy},
}

// benchSource is a generated document on disk with its bytes read once.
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

// forEachKind runs fn as one sub-benchmark per document kind with a freshly
// loaded document.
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

// BenchmarkLoad parses the document and its imported design system, and
// reports the heap the loaded model keeps alive.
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

// BenchmarkSave serialises the document to its .pen bytes.
func BenchmarkSave(b *testing.B) {
	forEachKind(b, func(b *testing.B, d *Document, _ benchSource) {
		for b.Loop() {
			if _, err := d.Bytes(); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// BenchmarkLayout expands every instance and lays out the whole document.
func BenchmarkLayout(b *testing.B) {
	forEachKind(b, func(b *testing.B, d *Document, _ benchSource) {
		for b.Loop() {
			d.Layout(EstimateMeasurer{})
		}
	})
}

// BenchmarkResolveReferences covers the reference steps of an edit:
// validating ref targets and cycles, expanding every instance with its
// descendant overrides, and evaluating every token-bound property.
func BenchmarkResolveReferences(b *testing.B) {
	forEachKind(b, func(b *testing.B, d *Document, _ benchSource) {
		var refs, bound []*Node
		d.EachNode(func(n *Node) bool {
			if n.IsRef() {
				refs = append(refs, n)
			}
			for _, v := range n.Props {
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
					for _, v := range n.Props {
						if s, ok := v.(string); ok && strings.HasPrefix(s, "$") {
							_, _ = d.Eval(s, t)
						}
					}
				}
			}
		})
	})
}
