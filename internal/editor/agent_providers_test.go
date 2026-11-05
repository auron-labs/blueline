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
