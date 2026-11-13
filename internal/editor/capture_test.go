package editor

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// withDPI returns a PNG whose pHYs chunk (inserted before IDAT) says dpi.
func withDPI(t *testing.T, dpi float64) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 200, 100))); err != nil {
		t.Fatal(err)
	}
	b := buf.Bytes()
	if dpi == 0 {
		return b
	}
	body := make([]byte, 9)
	ppm := uint32(dpi/0.0254 + 0.5)
	binary.BigEndian.PutUint32(body, ppm)
	binary.BigEndian.PutUint32(body[4:], ppm)
	body[8] = 1
	chunk := binary.BigEndian.AppendUint32(nil, 9)
	chunk = append(chunk, "pHYs"...)
	chunk = append(chunk, body...)
	chunk = append(chunk, 0, 0, 0, 0) // CRC is not read
	at := bytes.Index(b, []byte("IDAT")) - 4
	return append(b[:at:at], append(chunk, b[at:]...)...)
}

func TestPNGScale(t *testing.T) {
	for dpi, want := range map[float64]float64{0: 1, 72: 1, 144: 2, 216: 3} {
		if got := pngScale(withDPI(t, dpi)); got != want {
			t.Errorf("dpi %v: scale %v, want %v", dpi, got, want)
		}
	}
	if got := pngScale([]byte("junk")); got != 1 {
		t.Errorf("junk: scale %v, want 1", got)
	}
}

func TestImportCaptureCentresAtLogicalSize(t *testing.T) {
	s := selectionSession(t)
	s.viewW, s.viewH = 400, 200 // pan is 0,0 at zoom 1: centre is 200,100
	path := filepath.Join(t.TempDir(), "shot.png")
	if err := os.WriteFile(path, withDPI(t, 144), 0o644); err != nil {
		t.Fatal(err)
	}
	s.importCapture(path)
	sel := s.SelectionNodes()
	if len(sel) != 1 {
		t.Fatalf("selection = %d nodes", len(sel))
	}
	n := sel[0].Node
	fills, _ := n.Props["fill"].([]any)
	if url, _ := fills[0].(map[string]any)["url"].(string); !strings.HasPrefix(url, "assets/") {
		t.Errorf("capture stored at %q, want the content-addressed store", url)
	}
	if name := n.Str("name"); name != "Screenshot" {
		t.Errorf("layer named %q", name)
	}
	if w, h := n.NumOr("width", 0), n.NumOr("height", 0); w != 100 || h != 50 {
		t.Errorf("size %vx%v, want logical 100x50", w, h)
	}
	if x, y := n.NumOr("x", -1), n.NumOr("y", -1); x != 150 || y != 75 {
		t.Errorf("position %v,%v, want centred at 150,75", x, y)
	}

	s.importCapture(filepath.Join(t.TempDir(), "cancelled.png")) // no file: no-op
	if s.Status != "" {
		t.Errorf("cancel set status %q", s.Status)
	}
}

func TestImportedImagesDoNotOverlap(t *testing.T) {
	s := selectionSession(t)
	dir := t.TempDir()
	var boxes [][2]float64
	for _, name := range []string{"a.png", "b.png", "c.png"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, withDPI(t, 0), 0o644); err != nil {
			t.Fatal(err)
		}
		s.ImportPath(path)
		if s.Status != "" {
			t.Fatal(s.Status)
		}
		n := s.Doc.Children[len(s.Doc.Children)-1]
		x, _ := n.Num("x")
		w, _ := n.Num("width")
		boxes = append(boxes, [2]float64{x, x + w})
	}
	for i := 1; i < len(boxes); i++ {
		if boxes[i][0] < boxes[i-1][1] {
			t.Fatalf("image %d at x=%v overlaps the previous one, which ends at %v", i, boxes[i][0], boxes[i-1][1])
		}
	}
}
