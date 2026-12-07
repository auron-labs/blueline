package editor

import (
	"blueline/internal/agent"
	"blueline/internal/ble"
	"blueline/internal/projects"
	"blueline/internal/toolhost"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/auron-labs/mygo/ui"
)

func TestAgentConversationUI(t *testing.T) {
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	tt := ui.NewTester(func(c *ui.Context) { applyAppearance(c); a.agentView(c) }, 300, 720)
	if !tt.HasText("Design with your agent") {
		t.Fatalf("missing empty state: %v", tt.Texts())
	}
	a.agent.conversation().messages = append(a.agent.conversation().messages, agentMessage{Role: "You", Text: "Make the frame blue"}, agentMessage{Role: "Agent", Text: "Updated the frame"})
	tt.Frame()
	if !tt.HasText("Make the frame blue") || !tt.HasText("Updated the frame") {
		t.Fatal("conversation missing")
	}
	raw, _ := json.Marshal(a.agent.conversation().messages)
	if !bytes.Contains(raw, []byte("Make the frame blue")) {
		t.Fatalf("history lost message contents: %s", raw)
	}
	if err := tt.Click("New conversation"); err != nil {
		t.Fatal(err)
	}
	if len(a.agent.conversations) != 2 || tt.HasText("Make the frame blue") {
		t.Fatal("new conversation did not reset transcript")
	}
	if err := tt.Click("Agent conversations"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Open conversation Make the frame blue"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Make the frame blue") {
		t.Fatal("previous conversation lost")
	}
}

func TestAgentRepliesRenderMarkdown(t *testing.T) {
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	a.agent.conversation().messages = []agentMessage{{Role: "Agent", Text: "Updated **three** screens"}}
	tt := ui.NewTester(func(c *ui.Context) { applyAppearance(c); a.agentView(c) }, 300, 720)
	if tt.HasText("Updated **three** screens") || !tt.HasText("three") {
		t.Fatalf("reply was not rendered as markdown: %v", tt.Texts())
	}
}

func TestAgentCopyMessageMarkdown(t *testing.T) {
	var copied string
	write := writeMessageText
	writeMessageText = func(s string) { copied = s }
	t.Cleanup(func() { writeMessageText = write })

	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	a.nav.designs = testDesigns("Home.ble")
	const reply = "Updated **Home.ble**"
	sent := time.Date(time.Now().Year(), time.March, 4, 15, 6, 0, 0, time.Local)
	a.agent.conversation().messages = []agentMessage{{Role: "Agent", Text: reply, at: sent}}
	tt := ui.NewTester(func(c *ui.Context) { applyAppearance(c); a.agentView(c) }, 300, 720)
	if !tt.HasText("Mar 4, 15:06") {
		t.Fatalf("message time missing: %v", tt.Texts())
	}
	if err := tt.Click("Copy message"); err != nil {
		t.Fatal(err)
	}
	if copied != reply {
		t.Fatalf("copied %q, want %q", copied, reply)
	}
}

func TestAgentPanelFollowsTabs(t *testing.T) {
	pw := &workspace{}
	first, second := &editorApp{space: pw}, &editorApp{space: pw}
	first.panel().running = true
	if !second.panel().running {
		t.Fatal("the other tab of the window does not show the running turn")
	}
	pw.agent.stop()
	if !second.panel().closed {
		t.Fatal("closing the window left its agent running")
	}
}

func TestAgentCompletion(t *testing.T) {
	for _, mode := range []string{"success", "failure", "cancel", "closed", "answer"} {
		t.Run(mode, func(t *testing.T) {
			a := &editorApp{cv: newCanvas(ble.NewDocument())}
			conversation := a.agent.conversation()
			h := newTestHost(nil)
			saved := appTools
			appTools = h
			defer func() { appTools = saved }()
			dir := filepath.Join(t.TempDir(), ".blueline")
			project := projects.Project{Name: "P", Path: filepath.Dir(dir)}
			token, _, err := h.StartTurn(context.Background(), toolhost.TurnStart{Project: &project, Request: "tidy"})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			a.agent.running, a.agent.turn = true, token
			switch mode {
			case "failure":
				err = &agent.DiagnosticError{Err: errors.New("provider failed"), Diagnostics: "[session/create] phase=settings durationMs=11"}
			case "cancel":
				cancel()
			case "closed":
				a.agent.closed = true
			}
			a.finishAgent(ctx, conversation, token, "Made the home screen", err)
			text, ended, endErr := "", agentEnd(""), ""
			if len(conversation.messages) > 0 {
				text, ended, endErr = conversation.messages[0].Text, conversation.messages[0].ended, conversation.messages[0].endErr
			}
			switch mode {
			case "success":
				if text != "Made the home screen" {
					t.Fatalf("success message=%q", text)
				}
			case "answer":
				if text != "Made the home screen" {
					t.Fatalf("answer message=%q", text)
				}
			case "failure":
				if ended != endFailed || text != "" || endErr != "provider failed" {
					t.Fatalf("failure message=%q ended=%q error=%q", text, ended, endErr)
				}
			case "cancel":
				if ended != endStopped || text != "" {
					t.Fatalf("canceled message=%q ended=%q", text, ended)
				}
			case "closed":
				if len(conversation.messages) != 0 {
					t.Fatal("closed panel received a result")
				}
				return
			}
			if a.agent.running || a.agent.turn != "" || h.ProjectBusy(&project, "") {
				t.Fatal("completion left the turn running")
			}
		})
	}
}
