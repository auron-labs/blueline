package editor

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"penpoc/internal/agent"
	"penpoc/internal/pen"
)

func TestAgentProviderSelection(t *testing.T) {
	a := &editorApp{sess: newSession(pen.NewDocument())}
	providers := []agent.Provider{{Name: "First · ACP"}, {Name: "Second · ACP"}}
	a.agent.setProviders(providers, nil)
	tt := ui.NewTester(func(c *ui.Context) { applyAppearance(c); a.agentView(c) }, 300, 800)
	if err := tt.Click("Local agent"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Second · ACP"); err != nil {
		t.Fatal(err)
	}
	if a.agent.provider != "Second · ACP" {
		t.Fatalf("selection=%q", a.agent.provider)
	}
	a.agent.setProviders(providers, nil)
	if a.agent.provider != "Second · ACP" {
		t.Fatal("refresh lost the selected provider")
	}
	a.agent.setProviders(providers[:1], nil)
	if a.agent.provider != "First · ACP" {
		t.Fatal("removed provider stayed selected")
	}
	a.agent.setProviders(nil, nil)
	tt.Frame()
	if a.agent.provider != "" || !tt.HasText(a.agent.discoveryNotice) {
		t.Fatal("no-agent state missing")
	}
}

func TestDefaultAgentPreferred(t *testing.T) {
	saved := appPrefs
	defer func() { appPrefs = saved }()
	providers := []agent.Provider{{Name: "First · ACP"}, {Name: "Second · ACP"}}

	appPrefs.DefaultAgent = "Second · ACP"
	var panel agentPanel
	panel.setProviders(providers, nil)
	if panel.provider != "Second · ACP" {
		t.Fatalf("default agent not selected: %q", panel.provider)
	}

	appPrefs.DefaultAgent = "Missing · ACP"
	panel = agentPanel{}
	panel.setProviders(providers, nil)
	if panel.provider != "First · ACP" {
		t.Fatalf("missing default did not fall back: %q", panel.provider)
	}
}

func TestSettingsWindowChoosesDefaultAgentAndModel(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	saved := appPrefs
	defer func() { appPrefs = saved }()
	appPrefs.DefaultAgent, appPrefs.AgentChoices = "", nil

	s := &settingsWindow{}
	s.agent.setProviders([]agent.Provider{{Name: "First · ACP"}, {Name: "Second · ACP"}}, nil)
	s.agent.options = agent.Options{Models: []agent.Choice{{ID: "big", Name: "Big"}, {ID: "small", Name: "Small"}}, DefaultModel: "big"}
	s.agent.optionsFor = s.agent.provider
	tt := ui.NewTester(s.view, 560, 420)

	if err := tt.Click("Agent"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Second · ACP"); err != nil {
		t.Fatal(err)
	}
	if appPrefs.DefaultAgent != "Second · ACP" {
		t.Fatalf("default agent=%q", appPrefs.DefaultAgent)
	}
	s.agent.options = agent.Options{Models: []agent.Choice{{ID: "big", Name: "Big"}, {ID: "small", Name: "Small"}}, DefaultModel: "big"}
	tt.Frame()
	if err := tt.Click("Model"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Small"); err != nil {
		t.Fatal(err)
	}
	if got := appPrefs.AgentChoices["Second · ACP"].Model; got != "small" {
		t.Fatalf("model=%q", got)
	}
}
