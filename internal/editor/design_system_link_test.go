//go:build harness

package editor

import (
	"testing"
	"time"
)

func TestLeftBarOpensOnAgentAndRightPanelOnProperties(t *testing.T) {
	_, tt := newChromeTester(t, 1440, 900)
	for _, text := range []string{"Agent", "Layers", "Assets", "Comments", "Design with your agent", "Properties", "Design", "Project"} {
		if !tt.HasText(text) {
			t.Fatalf("missing %q in %v", text, tt.Texts())
		}
	}
	if tt.HasText("Project designs") {
		t.Fatal("project designs belong in the right panel's Project tab")
	}
	if !tt.HasText("Component libraries") {
		t.Fatalf("the right panel should open on the design settings: %v", tt.Texts())
	}
}

func TestProjectTabListsDesignsAndMarksLinkedSystem(t *testing.T) {
	a, cleanup, err := newHarnessEditor("../../fixtures")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	a.sidebarTab = ""
	tt := newTester(a.view, 1440, 900)
	if !tt.HasText("Romlin") || !tt.HasText("Change design system") {
		t.Fatalf("the agent header should show the linked system: %v", tt.Texts())
	}
	if tt.HasText("Project designs") {
		t.Fatal("project designs shown before the Project tab was opened")
	}
	if err := tt.Click("Project"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Project designs") || !tt.HasText("Linked") {
		t.Fatalf("the Project tab should list designs and mark the linked system: %v", tt.Texts())
	}
	if err := tt.Click("Properties"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("Project designs") {
		t.Fatal("the Properties tab did not restore the inspector")
	}
}

func TestDesignSystemLinkNeedsASavedDesign(t *testing.T) {
	_, tt := newChromeTester(t, 1440, 900)
	if err := tt.Hover("Link… design system"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(2 * time.Second)
	if !tt.HasText("Save the design before linking a system.") {
		t.Fatalf("an unsaved design cannot be linked: %v", tt.Texts())
	}
}
