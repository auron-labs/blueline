package editor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"penpoc/internal/agent"
	"penpoc/internal/history"
	"penpoc/internal/pen"
	"penpoc/internal/projects"
)

func TestAgentConversationUI(t *testing.T) {
	a := &editorApp{sess: newSession(pen.NewDocument())}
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
	a := &editorApp{sess: newSession(pen.NewDocument())}
	a.agent.conversation().messages = []agentMessage{{Role: "Agent", Text: "Updated **three** screens"}}
	tt := ui.NewTester(func(c *ui.Context) { applyAppearance(c); a.agentView(c) }, 300, 720)
	if tt.HasText("Updated **three** screens") || !tt.HasText("three") {
		t.Fatalf("reply was not rendered as markdown: %v", tt.Texts())
	}
}

func TestAgentStopsWithLastTabOfProject(t *testing.T) {
	first, second := &editorApp{tabKey: "/p"}, &editorApp{tabKey: "/p"}
	second.sharedPanel = first.panel()
	saved := editorApps
	editorApps = map[*mygo.Window]*editorApp{{}: first, {}: second}
	defer func() { editorApps = saved }()
	for w, app := range editorApps {
		if app == first {
			delete(editorApps, w)
		}
	}
	first.cancelAgent()
	if second.panel().closed {
		t.Fatal("closing one tab stopped the project's agent")
	}
	for w := range editorApps {
		delete(editorApps, w)
	}
	second.cancelAgent()
	if !second.panel().closed {
		t.Fatal("the agent kept running after the last tab closed")
	}
}

func TestAgentCompletion(t *testing.T) {
	for _, mode := range []string{"success", "failure", "cancel", "closed", "answer"} {
		t.Run(mode, func(t *testing.T) {
			a := &editorApp{sess: newSession(pen.NewDocument())}
			conversation := a.agent.conversation()
			h := &toolHost{}
			h.recordVersion = func(string, []byte, history.Reason) {}
			saved := appTools
			appTools = h
			defer func() { appTools = saved }()
			dir := filepath.Join(t.TempDir(), ".pen")
			home := filepath.Join(dir, "home.pen")
			project := projects.Project{Name: "P", Path: filepath.Dir(dir)}
			token, err := h.beginTurn(&project, "")
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			a.agent.running, a.agent.turn = true, token
			if mode != "answer" && mode != "failure" {
				doc := newSession(pen.NewDocument())
				h.sessions = map[string]*session{home: doc}
				payload, _ := json.Marshal(map[string]string{"filePath": home, "input": "doc.create('rectangle',{width:10,height:10})"})
				if _, err := h.callFrom(token, "execute", payload); err != nil {
					t.Fatal(err)
				}
			}
			switch mode {
			case "failure":
				err = &agent.DiagnosticError{Err: errors.New("provider failed"), Diagnostics: "[session/create] phase=settings durationMs=11"}
			case "cancel":
				cancel()
			case "closed":
				a.agent.closed = true
			}
			a.finishAgent(ctx, conversation, token, "Made the home screen", err)
			text := ""
			if len(conversation.messages) > 0 {
				text = conversation.messages[0].Text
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
				if !strings.Contains(text, "provider failed") || strings.Contains(text, "[session/create]") {
					t.Fatalf("failure message=%q", text)
				}
			case "cancel":
				if text != "Stopped before finishing." {
					t.Fatalf("canceled message=%q", text)
				}
			case "closed":
				if len(conversation.messages) != 0 {
					t.Fatal("closed panel received a result")
				}
				return
			}
			if a.agent.running || a.agent.turn != "" || len(h.turns) != 0 {
				t.Fatal("completion left the turn running")
			}
		})
	}
}
