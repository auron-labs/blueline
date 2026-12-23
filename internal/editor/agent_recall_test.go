package editor

import (
	"blueline/internal/agentchat"
	"blueline/internal/ble"
	"testing"

	"github.com/auron-labs/mygo/ui"
)

func TestAgentComposerUpRecallsProjectMessagesAndDownRestoresDraft(t *testing.T) {
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	a.agent.conversations = []*agentConversation{
		{ID: "older", Messages: []agentchat.Message{{Role: agentchat.RolePerson, Text: "first"}, {Role: agentchat.RoleAgent, Text: "ok"}}},
		{ID: "newer", Messages: []agentchat.Message{{Role: agentchat.RolePerson, Text: "second\nSelection: Card"}, {Role: agentchat.RolePerson, Text: "third\nline two"}}},
	}
	a.agent.conversations[0].Updated = a.agent.conversations[1].Updated.Add(-1)
	tt := newTester(func() { a.agentView() }, 320, 900)
	settle(tt)
	if err := tt.Click("Message to agent"); err != nil {
		t.Fatal(err)
	}
	a.agent.prompt = "draft"
	settle(tt)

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
		settle(tt)
		if a.agent.prompt != step.want {
			t.Fatalf("after %v the composer holds %q, want %q", step.key, a.agent.prompt, step.want)
		}
	}
}
