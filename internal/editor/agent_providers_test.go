//go:build harness

package editor

import (
	"blueline/internal/agent"
	"blueline/internal/ble"
	"strings"
	"testing"

	"github.com/auron-labs/mygo/ui"
)

func TestAgentProviderSelection(t *testing.T) {
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	providers := []agent.Provider{{Name: "First · ACP"}, {Name: "Second · ACP"}}
	a.agent.setProviders(a.cv.sh.prefs, providers, nil)
	tt := newTester(func() { a.agentView() }, 300, 800)
	for _, label := range []string{"Model", "Local agent", "Second · ACP"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if !a.agent.modelOpen {
		t.Fatal("choosing an agent closed the menu before a model could be chosen")
	}
	if a.agent.provider != "Second · ACP" {
		t.Fatalf("selection=%q", a.agent.provider)
	}
	a.agent.setProviders(a.cv.sh.prefs, providers, nil)
	if a.agent.provider != "Second · ACP" {
		t.Fatal("refresh lost the selected provider")
	}
	a.agent.setProviders(a.cv.sh.prefs, providers[:1], nil)
	if a.agent.provider != "First · ACP" {
		t.Fatal("removed provider stayed selected")
	}
	a.agent.setProviders(a.cv.sh.prefs, nil, nil)
	settle(tt)
	if a.agent.provider != "" || !tt.HasText(a.agent.discoveryNotice) || !tt.HasText("No agent found") {
		t.Fatal("no-agent state missing")
	}
}

func TestDefaultAgentPreferred(t *testing.T) {
	providers := []agent.Provider{{Name: "First · ACP"}, {Name: "Second · ACP"}}

	prefs := loadPrefs("")
	prefs.DefaultAgent = "Second · ACP"
	var panel agentPanel
	panel.setProviders(prefs, providers, nil)
	if panel.provider != "Second · ACP" {
		t.Fatalf("default agent not selected: %q", panel.provider)
	}

	prefs.DefaultAgent = "Missing · ACP"
	panel = agentPanel{}
	panel.setProviders(prefs, providers, nil)
	if panel.provider != "First · ACP" {
		t.Fatalf("missing default did not fall back: %q", panel.provider)
	}
}

func TestSettingsWindowChoosesDefaultAgentAndModel(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	sh := newShell()
	w := testWindow(&editorWindow{sh: sh, dash: &dashboard{sh: sh}, home: true, settings: true})
	s := &w.prefs
	s.tab = "Agents"
	s.agent.setProviders(sh.prefs, []agent.Provider{{Name: "First · ACP"}, {Name: "Second · ACP"}}, nil)
	s.agent.options = agent.Options{Models: []agent.Choice{{ID: "big", Name: "Big"}, {ID: "small", Name: "Small"}}, DefaultModel: "big"}
	s.agent.optionsFor = s.agent.provider
	tt := newTester(w.settingsView, 1440, 900)

	if err := tt.Click("First · ACP"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Second · ACP"); err != nil {
		t.Fatal(err)
	}
	if sh.prefs.DefaultAgent != "Second · ACP" {
		t.Fatalf("default agent=%q", sh.prefs.DefaultAgent)
	}
	s.agent.options = agent.Options{Models: []agent.Choice{{ID: "big", Name: "Big"}, {ID: "small", Name: "Small"}}, DefaultModel: "big"}
	settle(tt)
	if err := tt.Click("Big"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Small"); err != nil {
		t.Fatal(err)
	}
	if got := sh.prefs.AgentChoices["Second · ACP"].Model; got != "small" {
		t.Fatalf("model=%q", got)
	}
}

func TestModelMenuChoosesModelAndReasoning(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	a.agent.setProviders(a.cv.sh.prefs, []agent.Provider{{Name: "First · ACP"}}, nil)
	a.agent.optionsFor = a.agent.provider
	a.agent.options = agent.Options{
		Models:       []agent.Choice{{ID: "big", Name: "Big"}, {ID: "small", Name: "Small"}},
		DefaultModel: "big",
		Efforts:      agent.Efforts{Choices: []agent.Choice{{ID: "low", Name: "Low"}, {ID: "high", Name: "High"}}, Default: "low"},
	}
	tt := newTester(func() { a.agentView() }, 360, 800)
	if !tt.HasText("Big · Default") {
		t.Fatalf("button without a choice: %v", tt.Texts())
	}
	if err := tt.Click("Model"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Small"); err != nil {
		t.Fatal(err)
	}
	if !a.agent.modelOpen {
		t.Fatal("choosing a model closed the menu before a level could be chosen")
	}
	if err := tt.Click("High"); err != nil {
		t.Fatal(err)
	}
	if a.agent.modelOpen || !tt.HasText("Small · High") {
		t.Fatalf("choosing a level: open=%v texts=%v", a.agent.modelOpen, tt.Texts())
	}
	if got := a.cv.sh.prefs.AgentChoices["First · ACP"]; got != (agentChoice{Model: "small", Effort: "high"}) {
		t.Fatalf("saved choice %+v", got)
	}
	if err := tt.Click("Model"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Default"); err != nil {
		t.Fatal(err)
	}
	if got := a.cv.sh.prefs.AgentChoices["First · ACP"].Effort; got != "" || !tt.HasText("Small · Default") {
		t.Fatalf("Default left effort %q", got)
	}
}

func TestModelMenuKeyboard(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	view, cleanup, err := harnessAgentSidebar("levels")("../../fixtures")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	tt := newTester(view, 360, 734)
	label := func() string {
		for _, text := range tt.Texts() {
			if strings.Contains(text, " · ") {
				return text
			}
		}
		return ""
	}
	if got := label(); got != "Sonnet 5.5 · Default" {
		t.Fatalf("label = %q", got)
	}
	// Down moves to Haiku and Enter picks it; the menu stays open for a level.
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if got := label(); got != "Haiku 5.5 · Default" || !tt.HasText("Reasoning") {
		t.Fatalf("after choosing a model: %q, menu open %v", got, tt.HasText("Reasoning"))
	}
	// Right moves to the levels, Down to Low; choosing it closes the menu.
	tt.Key(0, ui.KeyRight)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if got := label(); got != "Haiku 5.5 · Low" || tt.HasText("Reasoning") {
		t.Fatalf("after choosing a level: %q, menu open %v", got, tt.HasText("Reasoning"))
	}
}

func groupedModelPanel(t *testing.T) (*editorApp, *ui.Tester) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	a.agent.setProviders(a.cv.sh.prefs, []agent.Provider{{Name: "First · ACP"}}, nil)
	a.agent.optionsFor = a.agent.provider
	a.agent.options = agent.Options{
		Models: []agent.Choice{
			{ID: "a/opus", Name: "Opus", Group: "Anthropic"},
			{ID: "a/sonnet", Name: "Sonnet", Group: "Anthropic"},
			{ID: "o/sol", Name: "GPT Sol", Group: "OpenAI"},
			{ID: "o/astra", Name: "GPT Astra", Group: "OpenAI"},
		},
		DefaultModel: "a/sonnet",
		Efforts:      agent.Efforts{Choices: []agent.Choice{{ID: "low", Name: "Low"}, {ID: "high", Name: "High"}}, Default: "low"},
	}
	return a, newTester(func() { a.agentView() }, 360, 900)
}

func TestModelMenuGroupsSearchesAndPins(t *testing.T) {
	a, tt := groupedModelPanel(t)
	if err := tt.Click("Model"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Anthropic") || !tt.HasText("OpenAI") || tt.HasText("Pinned") {
		t.Fatalf("menu without a search or pins: %v", tt.Texts())
	}

	a.agent.togglePin(a.cv.sh.prefs, "o/astra")
	settle(tt)
	if !tt.HasText("Pinned") {
		t.Fatalf("pinned model missing from the menu: %v", tt.Texts())
	}
	sections := a.agent.modelSections(a.cv.sh.prefs, "")
	if len(sections) != 3 || sections[0].title != "Pinned" || sections[0].models[0].ID != "o/astra" {
		t.Fatalf("sections %+v", sections)
	}

	sections = a.agent.modelSections(a.cv.sh.prefs, "sol")
	if len(sections) != 1 || sections[0].title != "OpenAI" || sections[0].count != 2 || len(sections[0].models) != 1 {
		t.Fatalf("search sections %+v", sections)
	}
	if got := a.agent.modelSections(a.cv.sh.prefs, "anthropic"); len(got) != 1 || len(got[0].models) != 2 {
		t.Fatalf("a group name finds its models: %+v", got)
	}

	a.agent.togglePin(a.cv.sh.prefs, "o/astra")
	if len(a.agent.modelSections(a.cv.sh.prefs, "")) != 2 {
		t.Fatalf("unpinned model stayed pinned: %+v", a.agent.modelSections(a.cv.sh.prefs, ""))
	}
}

func TestModelMenuKeyboardPicksFilteredModel(t *testing.T) {
	a, tt := groupedModelPanel(t)
	if err := tt.Click("Model"); err != nil {
		t.Fatal(err)
	}
	tt.Type("gpt")
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if got := a.cv.sh.prefs.AgentChoices["First · ACP"].Model; got != "o/astra" {
		t.Fatalf("model after typing and arrowing: %q", got)
	}
	if !a.agent.modelOpen {
		t.Fatal("picking a model closed the menu before a level could be chosen")
	}
}
