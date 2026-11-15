package editor

// capture.go: "Capture Window…" imports a screenshot of another app's window.

import (
	"bytes"
	"encoding/binary"
	"os"

	"github.com/egoist/mygo"
)

// pngScale is the backing scale of a screenshot, from its pHYs chunk
// (screencapture writes 144 dpi on a 2x display), or 1 when it has none.
func pngScale(data []byte) float64 {
	const signatureLen, pixelsPerMetreAt72dpi = 8, 2834.6
	for i := signatureLen; i+8 <= len(data); {
		n := int(binary.BigEndian.Uint32(data[i:]))
		kind := data[i+4 : i+8]
		if bytes.Equal(kind, []byte("IDAT")) {
			return 1
		}
		if bytes.Equal(kind, []byte("pHYs")) {
			if n < 9 || i+8+n > len(data) || data[i+8+8] != 1 { // unit must be the metre
				return 1
			}
			ppm := float64(binary.BigEndian.Uint32(data[i+8:]))
			return max(1, float64(int(ppm/pixelsPerMetreAt72dpi+0.5)))
		}
		i += 12 + n
	}
	return 1
}

// importCapture imports the screenshot at path at the centre of the view, at
// logical size. An absent or empty file means the user cancelled.
func (s *canvas) importCapture(path string) {
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return
	}
	pl := imagePlacement{scale: pngScale(data), name: "Screenshot"}
	if s.DrawParent() == nil { // the view's centre isn't in an entered container's space
		centre := s.toDoc(P{s.viewW / 2, s.viewH / 2})
		pl.at = &centre
	}
	if err := s.importImage(path, pl); err != nil {
		s.Status = err.Error()
	}
}

// captureWindow runs the capture off the UI thread and imports the result
// back on it.
func (s *canvas) captureWindow() {
	tmp, err := os.CreateTemp("", "blueline-capture-*.png")
	if err != nil {
		s.Status = err.Error()
		return
	}
	tmp.Close()
	go func() {
		err := runScreenCapture(tmp.Name())
		s.runOnMain(func() {
			defer os.Remove(tmp.Name())
			if err != nil {
				s.Status = err.Error()
				return
			}
			s.importCapture(tmp.Name())
		})
	}()
}

// captureMenuItem is the Edit menu entry, or a hidden item where capture
// is unavailable.
func captureMenuItem() *mygo.MenuItem {
	if !captureSupported {
		return &mygo.MenuItem{Hidden: true}
	}
	return menuItem("captureWindow")
}
