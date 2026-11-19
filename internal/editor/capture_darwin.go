package editor

import (
	"errors"
	"fmt"
	"os/exec"

	"github.com/egoist/mygo/plugins/permissionflow"
)

const captureSupported = true

var errScreenRecordingDenied = errors.New("Blueline needs Screen Recording access to capture a window. Allow it in System Settings > Privacy & Security > Screen Recording, then quit and reopen Blueline. A build with a new signature needs its own permission.")

// runScreenCapture lets the user pick a window (Space switches to a region
// drag) and writes it as a PNG without the window shadow. Esc leaves path
// empty and exits 0.
func runScreenCapture(path string) error {
	// screencapture runs under this app's identity, and without access it
	// fails with an opaque error. macOS reports a grant only after a restart.
	if st, err := permissionflow.Check(permissionflow.ScreenRecording); err == nil && st == permissionflow.Denied {
		_ = permissionflow.OpenSettings(permissionflow.ScreenRecording)
		return errScreenRecordingDenied
	}
	if out, err := exec.Command("/usr/sbin/screencapture", "-i", "-W", "-o", path).CombinedOutput(); err != nil {
		return fmt.Errorf("screen capture: %w %s", err, out)
	}
	return nil
}
