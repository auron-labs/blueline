package editor

import (
	"blueline/internal/ble"
	"testing"

	"github.com/auron-labs/mygo/ui"
)

func TestAgentComposerUpRecallsProjectMessagesAndDownRestoresDraft(t *testing.T) {
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	a.agent.conversations = []*agentConversation{
		{id: "older", messages: []agentMessage{{Role: "You", Text: "first"}, {Role: "Agent", Text: "ok"}}},
		{id: "newer", messages: []agentMessage{{Role: "You", Text: "second\nSelection: Card"}, {Role: "You", Text: "third\nline two"}}},
	}
	a.agent.conversations[0].updated = a.agent.conversations[1].updated.Add(-1)
	tt := ui.NewTester(func(c *ui.Context) { applyAppearance(c); a.agentView(c) }, 320, 900)
	tt.Frame()
	if err := tt.Click("Message to agent"); err != nil {
		t.Fatal(err)
	}
	a.agent.prompt = "draft"
	tt.Frame()

	for _, step := range []struct {
		key  ui.Key
		want string
	}{
		{ui.KeyUp, "third\nline two"},
		{ui.KeyUp, "second"},
		{ui.KeyUp, "first"},
		{ui.KeyUp, "first"},
		{ui.KeyDown, "second"},
		{ui.KeyDown, "third\nline two"},
		{ui.KeyDown, "third\nline two"}, // moves the caret to the last line
		{ui.KeyDown, "draft"},
	} {
		tt.Key(0, step.key)
		tt.Frame()
		if a.agent.prompt != step.want {
			t.Fatalf("after %v the composer holds %q, want %q", step.key, a.agent.prompt, step.want)
		}
	}
}
