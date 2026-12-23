package editor

import (
	"context"
	"testing"
)

func TestClickingANotificationShowsItsProjectsAgent(t *testing.T) {
	w := sidebarWindow(map[string][]string{"a": {"a1.ble"}, "b": {"b1.ble"}}, "a", "b")
	sent := fakeNotifications(w.sh, true)
	a, b := w.spaces[0], w.spaces[1]
	raised := 0
	w.sh.window = w
	w.sh.desktop.raise = func(*editorWindow) { raised++ }

	b.agent.running = true
	b.editors[0].finishAgent(context.Background(), b.agent.conversation(), "", "Done", nil)
	b.editors[0].sidebarTab, b.editors[0].cv.showLayers = "Layers", false
	id := (*sent)[0].id

	for _, home := range []bool{false, true} {
		w.switchTo(a)
		w.home = home
		w.sh.openNotification(id)
		if w.home || w.active() != b {
			t.Fatalf("from home=%v the click did not show project b", home)
		}
		if b.editors[0].leftTab() != "Agent" || !b.editors[0].cv.showLayers {
			t.Fatalf("from home=%v the agent panel is hidden: tab %q", home, b.editors[0].leftTab())
		}
	}
	if raised != 2 {
		t.Fatalf("the window was raised %d times, want 2", raised)
	}

	// A project that can no longer be opened only brings the window forward.
	w.switchTo(a)
	w.sh.openNotification(projectNotification + "/code/gone")
	if raised != 3 || w.active() != a || len(w.spaces) != 2 {
		t.Fatalf("raised=%d shown=%q projects=%d", raised, w.active().name, len(w.spaces))
	}
}
