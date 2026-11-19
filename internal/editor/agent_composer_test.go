package editor

import (
	"testing"

	"blueline/internal/ble"

	"github.com/egoist/mygo/ui"
)

func TestAgentComposerShiftEnterContinuesLists(t *testing.T) {
	for _, tc := range []struct{ name, prompt, want string }{
		{"plain text breaks the line", "hello", "hello\n"},
		{"bullet continues", "- one", "- one\n- "},
		{"empty bullet ends the list", "- one\n- ", "- one\n"},
		{"number counts up", "1. one", "1. one\n2. "},
		{"indent is kept", "- one\n  - two", "- one\n  - two\n  - "},
		{"empty number ends the list", "1. one\n2. ", "1. one\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &editorApp{cv: newCanvas(ble.NewDocument())}
			tt := ui.NewTester(func(c *ui.Context) { applyAppearance(c); a.agentView(c) }, 320, 900)
			tt.Frame()
			if err := tt.Click("Message to agent"); err != nil {
				t.Fatal(err)
			}
			a.agent.prompt = tc.prompt
			tt.Frame()
			tt.Key(ui.Ctrl, ui.KeyEnd)
			tt.Frame()
			tt.Key(ui.Shift, ui.KeyEnter)
			tt.Frame()
			if a.agent.prompt != tc.want {
				t.Fatalf("prompt = %q, want %q", a.agent.prompt, tc.want)
			}
		})
	}
}

func TestAgentComposerEnterSendsInsteadOfBreakingTheLine(t *testing.T) {
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	tt := ui.NewTester(func(c *ui.Context) { applyAppearance(c); a.agentView(c) }, 320, 900)
	tt.Frame()
	if err := tt.Click("Message to agent"); err != nil {
		t.Fatal(err)
	}
	a.agent.prompt = "hello"
	tt.Frame()
	tt.Key(ui.Ctrl, ui.KeyEnd)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.agent.prompt != "hello" {
		t.Fatalf("Enter changed the prompt to %q", a.agent.prompt)
	}
}
