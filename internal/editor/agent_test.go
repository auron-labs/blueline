package editor

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"penpoc/internal/agent"
	"penpoc/internal/pen"
)

func TestAgentConversationUI(t *testing.T) {
	a := &editorApp{sess: newSession(pen.NewDocument())}
	tt := ui.NewTester(func(c *ui.Context) { applyAppearance(c); a.agentView(c) }, 300, 720)
	if !tt.HasText("Design with your agent") {
		t.Fatalf("missing empty state: %v", tt.Texts())
	}
	a.agent.conversation().messages = append(a.agent.conversation().messages, agentMessage{"You", "Make the frame blue"}, agentMessage{"Agent", "Updated the frame"})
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
	if len(a.agent.conversations) != 2 || a.agent.selected != "Conversation 2" || tt.HasText("Make the frame blue") {
		t.Fatal("new conversation did not reset transcript")
	}
	a.agent.selected = "Conversation 1"
	tt.Frame()
	if !tt.HasText("Make the frame blue") {
		t.Fatal("previous conversation lost")
	}
}

func TestAgentCompletion(t *testing.T) {
	for _, mode := range []string{"success", "cancel", "reload", "closed"} {
		t.Run(mode, func(t *testing.T) {
			doc := pen.NewDocument()
			a := &editorApp{sess: newSession(doc)}
			conversation := a.agent.conversation()
			snapshot, _ := doc.Bytes()
			candidate, err := agent.ParseDocument(`{"version":"2.22","children":[{"id":"added","type":"rectangle","width":120,"height":80}]}`, snapshot, "")
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			request := agentRequest{ctx, conversation, doc, snapshot, ""}
			a.agent.running = true
			switch mode {
			case "cancel":
				cancel()
			case "reload":
				a.sess.doc = pen.NewDocument()
				a.sess.ws.Doc = a.sess.doc
			case "closed":
				a.agent.closed = true
			}
			a.finishAgent(request, agent.Reply{Summary: "Added the requested rectangle"}, candidate, nil)
			if mode == "success" {
				if a.sess.doc.Find("added") == nil || a.sess.ws.UndoLabel() != "Agent changes" {
					t.Fatal("successful response was not applied")
				}
				if !strings.Contains(conversation.messages[0].Text, "Applied as one undo step") {
					t.Fatalf("success message=%q", conversation.messages[0].Text)
				}
				if ctx.Err() != nil {
					t.Fatalf("completion canceled successful context: %v", ctx.Err())
				}
			} else if a.sess.doc.Find("added") != nil {
				t.Fatal("canceled, reloaded, or closed document accepted response")
			}
			if mode != "closed" && a.agent.running {
				t.Fatal("completion left running state set")
			}
		})
	}
}
