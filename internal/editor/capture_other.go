//go:build !darwin && !windows

package editor

import "errors"

// shortcut: window capture is macOS and Windows only; Linux needs the XDG
// desktop portal's Screenshot request to work on Wayland.
const (
	captureSupported = false
	captureGlobal    = false
)

var captureKey shortcut

func runScreenCapture(string) (float64, error) {
	return 0, errors.New("window capture needs macOS or Windows")
}
