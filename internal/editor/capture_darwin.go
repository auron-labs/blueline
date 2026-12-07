package editor

import (
	"errors"
	"fmt"
	"os"
	"os/exec"

	"github.com/auron-labs/mygo/plugins/permissionflow"
	"github.com/auron-labs/mygo/ui"
)

const (
	captureSupported = true
	captureGlobal    = false
)

var captureKey = cmdShiftKey(ui.KeyI)

var errScreenRecordingDenied = errors.New("Blueline needs Screen Recording access to capture a window. Allow it in System Settings > Privacy & Security > Screen Recording, then quit and reopen Blueline. A build with a new signature needs its own permission.")

// runScreenCapture lets the user pick a window (Space switches to a region
// drag) and writes it as a PNG without the window shadow. Esc leaves path
// empty and exits 0.
func runScreenCapture(path string) (scale float64, err error) {
	// screencapture runs under this app's identity, and without access it
	// fails with an opaque error. macOS reports a grant only after a restart.
	if st, err := permissionflow.Check(permissionflow.ScreenRecording); err == nil && st == permissionflow.Denied {
		_ = permissionflow.OpenSettings(permissionflow.ScreenRecording)
		return 0, errScreenRecordingDenied
	}
	if out, err := exec.Command("/usr/sbin/screencapture", "-i", "-W", "-o", path).CombinedOutput(); err != nil {
		return 0, fmt.Errorf("screen capture: %w %s", err, out)
	}
	data, err := os.ReadFile(path) //nolint:gosec // G304: the temporary file the caller made
	if err != nil {
		return 0, fmt.Errorf("read screen capture: %w", err)
	}
	return pngScale(data), nil
}
