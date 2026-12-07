package editor

import (
	"blueline/internal/ble"
	"strings"
	"testing"
	"time"

	"github.com/auron-labs/mygo/ui"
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

func TestAgentComposerGrowsWithThePrompt(t *testing.T) {
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	tt := ui.NewTester(func(c *ui.Context) { applyAppearance(c); a.agentView(c) }, 320, 900)
	height := func(prompt string) float32 {
		t.Helper()
		a.agent.prompt = prompt
		tt.Frame()
		r, ok := tt.Find("Message to agent")
		if !ok {
			t.Fatal("prompt field not found")
		}
		return r.H
	}
	empty := height("")
	if few := height("one\ntwo"); few != empty {
		t.Errorf("two lines changed the height from %v to %v", empty, few)
	}
	grown := height(strings.Repeat("line\n", 6))
	if grown <= empty {
		t.Errorf("seven lines kept the height at %v", grown)
	}
	capped := height(strings.Repeat("line\n", 40))
	if capped <= grown || capped != height(strings.Repeat("line\n", 80)) {
		t.Errorf("the height does not stop growing: %v", capped)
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

func TestAgentComposerDoubleEscapeStopsTheTurn(t *testing.T) {
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	stopped := false
	a.agent.running, a.agent.cancel = true, func() { stopped = true }
	tt := ui.NewTester(func(c *ui.Context) { applyAppearance(c); a.agentView(c) }, 320, 900)
	tt.Frame()
	if err := tt.Click("Message to agent"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if stopped {
		t.Fatal("one Esc stopped the turn")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !stopped || !tt.HasText("Stopping…") {
		t.Fatalf("second Esc did not stop the turn: %v", tt.Texts())
	}
}

func TestAgentEscapesFarApartDoNotStop(t *testing.T) {
	stopped := false
	p := &agentPanel{running: true, cancel: func() { stopped = true }}
	now := time.Now()
	p.escapeKey(now)
	p.escapeKey(now.Add(doubleEscape + time.Millisecond))
	if stopped {
		t.Fatal("Esc presses far apart stopped the turn")
	}
	p.escapeKey(now.Add(doubleEscape + 100*time.Millisecond))
	if !stopped {
		t.Fatal("a quick second Esc did not stop the turn")
	}
}
