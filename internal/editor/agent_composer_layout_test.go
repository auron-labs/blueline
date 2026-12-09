package editor

import (
	"testing"

	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// restorePrefs undoes what a harness fixture sets in the preferences, which
// the other tests render with.
func restorePrefs(t *testing.T) {
	t.Helper()
	saved := appPrefs
	t.Cleanup(func() { appPrefs = saved })
}

// The composer's bottom row gives way in the model chip's label alone: the
// usage pill and the Stop button keep their width and stay inside the card.
func TestComposerRowKeepsControlsInsideTheCard(t *testing.T) {
	restorePrefs(t)
	for _, tc := range []struct {
		state  string
		width  float32
		inside []string
	}{
		{"usage-tokens", 360, []string{"Sonnet 5.5 · Default", "450.7k tokens used"}},
		{"usage-tokens", sidebarSize.min, []string{"Sonnet 5.5 · Default", "450.7k tokens used"}},
		{"feed-plan-collapsed", 360, []string{"Cancel agent"}},
		{"feed-plan-collapsed", sidebarSize.min, []string{"Cancel agent"}},
	} {
		view, cleanup, err := HarnessAgentSidebar(tc.state)("../../fixtures")
		if err != nil {
			t.Fatal(err)
		}
		appPrefs.SidebarWidth = tc.width
		tt := newTester(view, 1000, 800)
		field, ok := tt.Find("Message to agent")
		if !ok {
			t.Fatalf("%s: no composer in %v", tc.state, tt.Texts())
		}
		right := field.X + field.W
		for _, label := range tc.inside {
			r, ok := tt.Find(label)
			if !ok {
				t.Errorf("%s at %v: no %q in %v", tc.state, tc.width, label, tt.Texts())
				continue
			}
			if r.X+r.W > right+0.5 {
				t.Errorf("%s at %v: %q ends at %v, past the card's content edge %v", tc.state, tc.width, label, r.X+r.W, right)
			}
		}
		tt.Close()
		cleanup()
	}
}

// The usage pill keeps its whole figure even in the narrowest sidebar.
func TestComposerUsagePillKeepsItsFigure(t *testing.T) {
	restorePrefs(t)
	view, cleanup, err := HarnessAgentSidebar("usage-tokens")("../../fixtures")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	appPrefs.SidebarWidth = sidebarSize.min
	tt := newTester(view, 1000, 800)
	defer tt.Close()
	pill, ok := tt.Find("450.7k")
	if !ok {
		t.Fatalf("no pill figure in %v", tt.Texts())
	}
	if w := ui.ShapeText("450.7k", style.Of(style.FontSize(12), style.FontWeight(500), style.Font("Inter")), 0).Width; pill.W < w-0.5 {
		t.Errorf("the figure is %v wide, its text needs %v", pill.W, w)
	}
}

// With nothing else in the row, the default sidebar shows the chip's label whole.
func TestComposerChipShowsItsLabelWhenIdle(t *testing.T) {
	restorePrefs(t)
	view, cleanup, err := HarnessAgentSidebar("new")("../../fixtures")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	appPrefs.SidebarWidth = 360
	tt := newTester(view, 1000, 800)
	defer tt.Close()
	chip, ok := tt.Find("Sonnet 5.5 · Default")
	if !ok {
		t.Fatalf("no model chip in %v", tt.Texts())
	}
	if w := ui.ShapeText("Sonnet 5.5 · Default", style.Of(style.FontSize(12), style.FontWeight(500), style.Font(monoFont)), 0).Width; chip.W < w-0.5 {
		t.Errorf("the chip text is %v wide, its text needs %v", chip.W, w)
	}
}
