package session

import (
	"path/filepath"
	"testing"
)

// BenchmarkExportImage exports the whole of a large document to a file at the
// default 2x, the path Export PNG / JPEG / PDF takes with nothing selected:
// paint, encode and write.
func BenchmarkExportImage(b *testing.B) {
	for _, format := range []string{"png", "jpg", "pdf"} {
		b.Run(format, func(b *testing.B) {
			forEachBenchKind(b, func(b *testing.B, open func() *Session) {
				s := open()
				out := filepath.Join(b.TempDir(), "export."+format)
				if _, err := s.Export(out, format, 2); err != nil { // decode images once
					b.Fatal(err)
				}
				b.ResetTimer()
				for b.Loop() {
					if _, err := s.Export(out, format, 2); err != nil {
						b.Fatal(err)
					}
				}
			})
		})
	}
}

// BenchmarkExportSlidesPDF exports every top-level frame of a large document
// as one page each of a PDF at the default 2x.
func BenchmarkExportSlidesPDF(b *testing.B) {
	forEachBenchKind(b, func(b *testing.B, open func() *Session) {
		s := open()
		out := filepath.Join(b.TempDir(), "slides.pdf")
		if err := s.ExportSlidesPDF(out, 2); err != nil {
			b.Fatal(err)
		}
		b.ReportMetric(float64(len(s.Slides())), "pages")
		b.ResetTimer()
		for b.Loop() {
			if err := s.ExportSlidesPDF(out, 2); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// BenchmarkExportSVG writes the whole of a large document as SVG markup.
func BenchmarkExportSVG(b *testing.B) {
	forEachBenchKind(b, func(b *testing.B, open func() *Session) {
		s := open()
		out := filepath.Join(b.TempDir(), "export.svg")
		for b.Loop() {
			if _, err := s.Export(out, "svg", 0); err != nil {
				b.Fatal(err)
			}
		}
	})
}
