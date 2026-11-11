package editor

import (
	"fmt"
	"os/exec"
)

const captureSupported = true

// runScreenCapture lets the user pick a window (Space switches to a region
// drag) and writes it as a PNG without the window shadow. Esc leaves path
// empty and exits 0.
func runScreenCapture(path string) error {
	if out, err := exec.Command("/usr/sbin/screencapture", "-i", "-W", "-o", path).CombinedOutput(); err != nil {
		return fmt.Errorf("screen capture: %w %s", err, out)
	}
	return nil
}
