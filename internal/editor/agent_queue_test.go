package editor

import (
	"blueline/internal/agent"
	"blueline/internal/ble"
	"blueline/internal/projects"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/ui"
)

// chatTest is the Agent panel of a saved design, with an agent whose turns the
// test ends.
type chatTest struct {
	*ui.Tester
	t       *testing.T
	a       *editorApp
	started chan agent.Request
	end     chan error
}

func newChatTest(t *testing.T) *chatTest {
	t.Helper()
	project := projects.Project{Name: "P", Path: t.TempDir()}
	path := filepath.Join(project.Path, ".blueline", "home.ble")
	doc := ble.NewDocument()
	doc.AddChild(nil, ble.NewNode("card", "frame", map[string]any{"name": "Card", "width": 100., "height": 100.}))
	sh := newShell()
	sh.tools = newTestHost(nil)
	fakeNotifications(sh, false)
	c := &chatTest{t: t, started: make(chan agent.Request, 1), end: make(chan error)}
	sh.runAgent = func(ctx context.Context, _ agent.Provider, req agent.Request) (string, error) {
		c.started <- req
		select {
		case err := <-c.end:
			return "Done", err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	c.a = &editorApp{
		doc: &stubDocument{state: mygo.DocumentState{Name: "home", Path: path}},
		cv:  sh.newCanvas(doc),
		nav: editorNavigation{current: &project, path: path},
	}
	c.a.agent.setProviders(sh.prefs, []agent.Provider{{Name: "First · ACP"}}, nil)
	c.Tester = newTester(func() {
		c.a.cv.runOnMain = onContext(ui.Current())
		c.a.agentView()
	}, 360, 900)
	settleUntil(t, c.Tester, func() bool { return !c.a.agent.loadingHistory })
	t.Cleanup(func() {
		c.a.agent.stop(sh.tools)
		conversationFiles.wait()
	})
	return c
}

// send writes text in the composer and presses Enter.
func (c *chatTest) send(text string) {
	c.t.Helper()
	c.click("Message to agent")
	c.Type(text)
	c.Key(0, ui.KeyEnter)
	settle(c.Tester)
}

func (c *chatTest) click(label string) {
	c.t.Helper()
	if err := c.Click(label); err != nil {
		c.t.Fatalf("%v in %v", err, c.Texts())
	}
	settle(c.Tester)
}

// request waits for the next turn and returns what it asks of the agent.
func (c *chatTest) request() agent.Request {
	c.t.Helper()
	var req agent.Request
	settleUntil(c.t, c.Tester, func() bool {
		select {
		case req = <-c.started:
			return true
		default:
			return false
		}
	})
	return req
}

func (c *chatTest) finish(err error) {
	c.t.Helper()
	select {
	case c.end <- err:
	case <-time.After(10 * time.Second):
		c.t.Fatal("no turn is running")
	}
}

func (c *chatTest) idle() {
	c.t.Helper()
	settleUntil(c.t, c.Tester, func() bool { return !c.a.agent.running })
}

func TestMessagesWrittenDuringATurnAreSentAfterItInOrder(t *testing.T) {
	c := newChatTest(t)
	c.send("first")
	if req := c.request(); !strings.Contains(req.Prompt, "first") {
		t.Fatalf("request %q", req.Prompt)
	}

	// The second message takes what was attached to it along.
	notes := writeAttachmentFile(t, "notes.md", []byte("Use teal"))
	c.a.cv.Sel = []string{"card"}
	c.a.agent.skill = &agentSkill{name: "tone", kind: addedSkill, path: writeSkill(t, filepath.Join(t.TempDir(), "tone"), "Be kind.")}
	if !c.DropFiles(pt(160, 300), notes) {
		t.Fatal("the panel did not take the file")
	}
	settleUntil(t, c.Tester, func() bool { return c.HasText("notes.md") })
	c.send("second")
	c.a.cv.Sel = nil
	c.send("third")
	if !c.HasText("Queued") || c.a.agent.prompt != "" || c.a.agent.skill != nil || len(c.a.agent.attachments) != 0 {
		t.Fatalf("queued messages left a draft: %+v, %v", c.a.agent.prompt, c.Texts())
	}

	c.finish(nil)
	second := c.request().Prompt
	for _, part := range []string{"second", "Use teal", "card", "Be kind."} {
		if !strings.Contains(second, part) {
			t.Errorf("the queued message lacks %q: %s", part, second)
		}
	}
	c.finish(nil)
	if third := c.request().Prompt; !strings.Contains(third, "third") {
		t.Errorf("request %q", third)
	}
	settle(c.Tester)
	if c.HasText("Queued") {
		t.Errorf("sent messages stayed queued: %v", c.Texts())
	}
	c.finish(nil)
	c.idle()
}

func TestQueuedMessagesWaitForThePersonAfterATurnThatDidNotFinish(t *testing.T) {
	for _, tc := range []struct {
		name string
		end  func(*chatTest)
	}{
		{"stopped", func(c *chatTest) { c.click("Stop") }},
		{"failed", func(c *chatTest) { c.finish(errors.New("boom")) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newChatTest(t)
			c.send("first")
			c.request()
			c.send("second")
			c.send("third")
			tc.end(c)
			c.idle()
			if len(c.started) != 0 || len(c.a.agent.conversation().queue) != 2 || !c.HasText("Not sent") {
				t.Fatalf("the queue did not wait: %v", c.Texts())
			}

			// It stays with its conversation.
			held := c.a.agent.conversation()
			c.click("New conversation")
			if c.HasText("second") || len(c.a.agent.conversation().queue) != 0 {
				t.Fatalf("a new conversation shows the queue: %v", c.Texts())
			}
			c.a.agent.selected = held.ID
			settle(c.Tester)

			c.click("Send now")
			if req := c.request(); !strings.Contains(req.Prompt, "second") {
				t.Fatalf("request %q", req.Prompt)
			}
			c.finish(nil)
			c.request() // the third follows
			c.finish(nil)
			c.idle()
		})
	}
}

func TestQueuedMessagesAreEditedAndRemoved(t *testing.T) {
	c := newChatTest(t)
	c.send("first")
	c.request()
	c.a.cv.Sel = []string{"card"}
	c.send("second")
	c.a.cv.Sel = nil

	c.click("Edit queued message")
	if c.a.agent.prompt != "second" || len(c.a.agentSelection()) != 1 || c.HasText("Queued") || !c.Focused("Message to agent") {
		t.Fatalf("editing gave %q with %d layers: %v", c.a.agent.prompt, len(c.a.agentSelection()), c.Texts())
	}
	c.Key(0, ui.KeyEnter)
	settle(c.Tester)
	c.click("Remove queued message")
	if c.HasText("second") {
		t.Fatalf("removed message still shown: %v", c.Texts())
	}
	c.finish(nil)
	c.idle()
	if len(c.started) != 0 {
		t.Fatal("a removed message was sent")
	}
}

func TestAMessageThatCannotBeSentComesBack(t *testing.T) {
	c := newChatTest(t)
	notes := writeAttachmentFile(t, "notes.md", []byte("Use teal"))
	attach := func() {
		c.a.agent.attachFiles(c.a.cv.runOnMain, []string{notes})
		settleUntil(t, c.Tester, func() bool { return c.HasText("notes.md") })
	}
	attach()
	if err := os.Remove(notes); err != nil {
		t.Fatal(err)
	}
	c.send("match the notes")
	c.idle()
	if c.a.agent.prompt != "match the notes" || len(c.a.agent.attachments) != 1 || len(c.a.agent.conversation().Messages) != 0 || !c.HasText(c.a.agent.notice) {
		t.Fatalf("draft %q, notice %q: %v", c.a.agent.prompt, c.a.agent.notice, c.Texts())
	}

	// A queued one goes back to the queue.
	c.a.agent.clearDraft()
	settle(c.Tester)
	c.send("first")
	c.request()
	if err := os.WriteFile(notes, []byte("Use teal"), 0o600); err != nil {
		t.Fatal(err)
	}
	attach()
	c.send("second")
	if err := os.Remove(notes); err != nil {
		t.Fatal(err)
	}
	c.finish(nil)
	settleUntil(t, c.Tester, func() bool { return c.HasText("Not sent") })
	if len(c.started) != 0 || c.a.agent.notice == "" || len(c.a.agent.conversation().Messages) != 2 {
		t.Fatalf("notice %q, %d messages: %v", c.a.agent.notice, len(c.a.agent.conversation().Messages), c.Texts())
	}
}

func TestMentionMenuCompletesAFile(t *testing.T) {
	c := newChatTest(t)
	if err := os.WriteFile(filepath.Join(c.a.activeProject().Path, "brief.md"), []byte("Teal"), 0o600); err != nil {
		t.Fatal(err)
	}
	c.click("Message to agent")
	c.Type("match @br")
	settleUntil(t, c.Tester, func() bool { return c.HasText("brief.md") })
	c.Key(0, ui.KeyEnter)
	settle(c.Tester)
	if c.a.agent.prompt != "match @brief.md " || c.a.agent.mentionMenuOpen() {
		t.Fatalf("prompt %q, menu %v", c.a.agent.prompt, c.Texts())
	}
	c.Key(0, ui.KeyEnter)
	if req := c.request(); !strings.Contains(req.Prompt, "Teal") {
		t.Fatalf("the file did not go along: %s", req.Prompt)
	}
	c.finish(nil)
	c.idle()
}
