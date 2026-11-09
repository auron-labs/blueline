package editor

import (
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

// disableWindowAnimation stops AppKit zooming the window in each time it is
// shown, which makes switching tabs look like the window bouncing.
func disableWindowAnimation(w *mygo.Window) {
	const nsWindowAnimationBehaviorNone = 2
	objc.ID(w.NativeHandle()).Send(objc.RegisterName("setAnimationBehavior:"), nsWindowAnimationBehaviorNone)
}
