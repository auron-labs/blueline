package editor

// capture.go: "Capture Window…" imports a screenshot of another app's window.
// Each platform's file (capture_darwin.go, capture_windows.go and
// capture_other.go) defines captureSupported, captureGlobal, captureKey and
// runScreenCapture.

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io/fs"
	"os"

	"github.com/auron-labs/mygo"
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

// errOwnWindow is the capture of a Blueline window, which the global
// shortcut leaves out: it captures the window in front of Blueline.
var errOwnWindow = errors.New("own window")

// importCapture imports the screenshot at path, taken at the display's
// backing scale, into free space beside the content, at logical size, and
// selects it. An absent or empty file means the user cancelled.
func (s *canvas) importCapture(path string, scale float64) {
	data, err := os.ReadFile(path) //nolint:gosec // G304: reads the image path the caller passed
	if errors.Is(err, fs.ErrNotExist) || (err == nil && len(data) == 0) {
		return
	}
	if err != nil {
		s.Status = err.Error()
		return
	}
	pl := imagePlacement{scale: scale, name: "Screenshot", selectNew: true}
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
	if err := tmp.Close(); err != nil {
		s.Status = err.Error()
		return
	}
	inBackground(s.runOnMain, "canvas.captureWindow", func() func() {
		scale, err := runScreenCapture(tmp.Name())
		return func() {
			defer func() { _ = os.Remove(tmp.Name()) }()
			if errors.Is(err, errOwnWindow) {
				s.Status = "Switch to the window you want, then press " + s.sh.prefs.shortcutText(commandByID("captureWindow"))
				return
			}
			if err != nil {
				s.Status = err.Error()
				return
			}
			s.importCapture(tmp.Name(), scale)
		}
	})
}

// captureMenuItem is the Edit menu entry, or a hidden item where capture
// is unavailable.
func (sh *shell) captureMenuItem() *mygo.MenuItem {
	if !captureSupported {
		return &mygo.MenuItem{Hidden: true}
	}
	return sh.menuItem("captureWindow")
}
