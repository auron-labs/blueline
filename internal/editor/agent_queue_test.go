package editor

import (
	"blueline/internal/agent"
	"blueline/internal/agentchat"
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

// chatTest is the Agent panel of a project, seen from its open designs, with an
// agent whose turns the test ends.
type chatTest struct {
	*ui.Tester
	t       *testing.T
	a       *editorApp // the design open from the start
	space   *workspace
	project projects.Project
	post    func(func())
	started chan agent.Request
	end     chan error
}

func newChatTest(t *testing.T) *chatTest {
	t.Helper()
	sh := newShell()
	sh.tools = newTestHost(nil)
	fakeNotifications(sh, false)
	w := testWindow(&editorWindow{sh: sh})
	project := projects.Project{Name: "P", Path: t.TempDir()}
	c := &chatTest{t: t, space: w.openSpace(project.Path, project.Name), project: project, started: make(chan agent.Request, 1), end: make(chan error)}
	w.shown = func() documentHandle { return c.space.last }
	sh.runAgent = func(ctx context.Context, _ agent.Provider, req agent.Request) (string, error) {
		c.started <- req
		select {
		case err := <-c.end:
			return "Done", err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	c.space.agent.setProviders(sh.prefs, []agent.Provider{{Name: "First · ACP"}}, nil)
	c.a = c.open("home")
	c.navigated(c.a, &project)
	c.Tester = newTester(func() {
		c.post = onContext(ui.Current())
		ui.DynamicOn(live(w.selected), func(shown *editorApp) {
			if shown != nil {
				shown.agentView()
			}
		})
	}, 360, 900)
	settleUntil(t, c.Tester, func() bool { return !c.a.panel().loadingHistory })
	t.Cleanup(func() {
		c.space.agent.stop(sh.tools)
		conversationFiles.wait()
	})
	return c
}

// open shows a design in a new tab, whose navigation has not looked up the
// project yet.
func (c *chatTest) open(name string) *editorApp {
	doc := ble.NewDocument()
	doc.AddChild(nil, ble.NewNode("card", "frame", map[string]any{"name": "Card", "width": 100., "height": 100.}))
	path := filepath.Join(c.project.Path, ".blueline", name+".ble")
	handle := &stubDocument{state: mygo.DocumentState{Name: name, Path: path}}
	handle.onSelect = func() { c.space.last = handle }
	a := &editorApp{space: c.space, doc: handle, cv: c.space.window.sh.newCanvas(doc)}
	a.cv.runOnMain = func(fn func()) { c.post(fn) }
	c.space.editors = append(c.space.editors, a)
	handle.Select()
	return a
}

// navigated is a's navigation having found the design in project, nil for none.
func (c *chatTest) navigated(a *editorApp, project *projects.Project) {
	a.nav.path, a.nav.current = a.doc.Path(), project
}

// close closes a's tab.
func (c *chatTest) close(a *editorApp) {
	c.space.remove(a)
	a.nav.close()
	settle(c.Tester)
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
	settleUntil(c.t, c.Tester, func() bool { return !c.space.agent.running })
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
	c.a.panel().skill = &agentSkill{name: "tone", kind: addedSkill, path: writeSkill(t, filepath.Join(t.TempDir(), "tone"), "Be kind.")}
	if !c.DropFiles(pt(160, 300), notes) {
		t.Fatal("the panel did not take the file")
	}
	// The file's name shows while it is read; the message needs it attached.
	settleUntil(t, c.Tester, func() bool { return len(c.a.panel().preparing) == 0 && c.HasText("notes.md") })
	c.send("second")
	c.a.cv.Sel = nil
	c.send("third")
	if !c.HasText("Queued") || c.a.panel().prompt != "" || c.a.panel().skill != nil || len(c.a.panel().attachments) != 0 {
		t.Fatalf("queued messages left a draft: %+v, %v", c.a.panel().prompt, c.Texts())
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
			if len(c.started) != 0 || len(c.a.panel().conversation().queue) != 2 || !c.HasText("Not sent") {
				t.Fatalf("the queue did not wait: %v", c.Texts())
			}

			// It stays with its conversation.
			held := c.a.panel().conversation()
			c.click("New conversation")
			if c.HasText("second") || len(c.a.panel().conversation().queue) != 0 {
				t.Fatalf("a new conversation shows the queue: %v", c.Texts())
			}
			c.a.panel().selected = held.ID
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

func (c *chatTest) wantRequest(text string) agent.Request {
	c.t.Helper()
	req := c.request()
	if !strings.Contains(req.Prompt, text) {
		c.t.Fatalf("request %q, want %q", req.Prompt, text)
	}
	return req
}

func TestHeldMessagesAreNotSentByALaterTurn(t *testing.T) {
	for _, tc := range []struct {
		name  string
		end   func(*chatTest)
		later func(*chatTest)
	}{
		{"stopped, then a message", func(c *chatTest) { c.click("Stop") }, func(c *chatTest) { c.send("by hand") }},
		{"failed, then a design command", func(c *chatTest) { c.finish(errors.New("boom")) }, func(c *chatTest) { c.a.runDesignCommand("by hand") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newChatTest(t)
			c.send("first")
			c.request()
			c.send("second")
			c.send("third")
			tc.end(c)
			c.idle()

			tc.later(c)
			c.wantRequest("by hand")
			c.send("fourth")
			if !c.HasText("Not sent") || c.HasText("Queued") {
				t.Fatalf("the later turn released the queue: %v", c.Texts())
			}
			c.finish(nil)
			c.idle()
			if queue := c.space.agent.conversation().queue; len(c.started) != 0 || len(queue) != 3 {
				t.Fatalf("the later turn sent a held message: %d waiting", len(queue))
			}

			c.click("Send now")
			for _, text := range []string{"second", "third", "fourth"} {
				c.wantRequest(text)
				c.finish(nil)
			}
			c.idle()
		})
	}
}

func TestSendNowDuringATurnFollowsIt(t *testing.T) {
	c := newChatTest(t)
	c.send("first")
	c.request()
	c.send("second")
	c.click("Stop")
	c.idle()
	c.send("by hand")
	c.request()
	c.click("Send now")
	if len(c.started) != 0 || c.HasText("Not sent") {
		t.Fatalf("Send now did not queue the message: %v", c.Texts())
	}
	c.finish(nil)
	c.wantRequest("second")
	c.finish(nil)
	c.idle()

	// Once nothing waits, a new message waits for its turn as usual.
	c.send("third")
	c.request()
	c.send("fourth")
	c.finish(nil)
	c.wantRequest("fourth")
	c.finish(nil)
	c.idle()
}

func TestRepeatedSendNowSendsOnce(t *testing.T) {
	c := newChatTest(t)
	c.send("first")
	c.request()
	c.send("second")
	c.click("Stop")
	c.idle()
	conversation := c.space.agent.conversation()
	c.space.agent.releaseQueue(conversation)
	c.space.agent.releaseQueue(conversation)
	c.wantRequest("second")
	c.finish(nil)
	c.idle()
	c.space.agent.releaseQueue(conversation)
	if len(c.started) != 0 || c.space.agent.running || len(conversation.Messages) != 4 {
		t.Fatalf("%d messages after sending two", len(conversation.Messages))
	}
}

func TestAStartDuringATurnLeavesTheTurnAlone(t *testing.T) {
	c := newChatTest(t)
	c.send("first")
	c.request()
	conversation := c.space.agent.conversation()
	c.a.runDesignCommand("/polish")
	returned := false
	c.a.startTurn(conversation, &agentRequest{from: c.a, text: "second"}, func() { returned = true })
	settle(c.Tester)
	if !returned || !c.space.agent.running || len(conversation.Messages) != 1 || c.space.agent.notice != "" {
		t.Fatalf("returned %v, running %v, %d messages, notice %q", returned, c.space.agent.running, len(conversation.Messages), c.space.agent.notice)
	}
	c.click("Stop") // still reaches the running turn
	c.idle()
	if len(conversation.Messages) != 2 || conversation.Messages[1].Ended != agentchat.Stopped {
		t.Fatalf("messages %+v", conversation.Messages)
	}
}

func TestStopWhileARequestIsPrepared(t *testing.T) {
	c := newChatTest(t)
	post, prepared := c.post, make(chan func(), 1)
	c.post = func(fn func()) { prepared <- fn }
	c.send("first")
	c.send("second")
	c.click("Stop")
	c.post = post
	post(<-prepared)
	c.idle()
	conversation := c.space.agent.conversation()
	if len(c.started) != 0 || len(conversation.Messages) != 2 || conversation.Messages[1].Ended != agentchat.Stopped || len(conversation.queue) != 1 || !c.HasText("Not sent") {
		t.Fatalf("messages %+v: %v", conversation.Messages, c.Texts())
	}
}

func TestATabWithoutItsProjectYetKeepsThePanel(t *testing.T) {
	c := newChatTest(t)
	c.send("first")
	c.request()
	c.send("second")
	c.click("Stop")
	c.idle()
	c.click("Message to agent")
	c.Type("a draft")
	settle(c.Tester)
	p := &c.space.agent
	conversation := p.conversation()
	kept := func(when string) {
		t.Helper()
		settle(c.Tester)
		if p.conversation() != conversation || len(conversation.queue) != 1 || p.prompt != "a draft" || !c.HasText("Not sent") {
			t.Fatalf("%s: %d waiting, draft %q: %v", when, len(conversation.queue), p.prompt, c.Texts())
		}
	}

	other := c.open("other")
	kept("before the project is known")
	if !other.sendBlocked() {
		t.Error("a message can be sent before its project is known")
	}
	c.navigated(other, &c.project)
	kept("once the project is known")
	if other.sendBlocked() {
		t.Error("the draft cannot be sent from the project's other design")
	}

	c.navigated(other, &projects.Project{Name: "Q", Path: t.TempDir()})
	settleUntil(t, c.Tester, func() bool { return !p.loadingHistory })
	if p.conversation() == conversation || p.prompt != "" || c.HasText("Not sent") {
		t.Fatalf("another project shows the first one's conversation: %v", c.Texts())
	}
	project := p.conversation()
	c.navigated(other, nil)
	settleUntil(t, c.Tester, func() bool { return !p.loadingHistory })
	if p.conversation() == project {
		t.Fatal("a design outside every project shows a project's conversation")
	}
}

func TestAMessageOutlivesTheTabItWasWrittenIn(t *testing.T) {
	c := newChatTest(t)
	other := c.open("other")
	c.navigated(other, &c.project)
	settle(c.Tester)
	c.send("first")
	c.request()
	c.a.doc.Select()
	settle(c.Tester)
	c.a.cv.Sel = []string{"card"}
	c.send("second")
	c.send("third")
	c.close(c.a)
	c.finish(nil)
	second := c.wantRequest("second").Prompt
	if !strings.Contains(second, "Current design: "+other.doc.Path()) || !strings.Contains(second, c.a.doc.Path()) || strings.Contains(second, `"card"`) {
		t.Fatalf("request %s", second)
	}

	// With no design open the rest waits for the person.
	c.close(other)
	c.finish(nil)
	c.idle()
	if len(c.started) != 0 {
		t.Fatal("a message was sent from a closed design")
	}
	c.navigated(c.open("third"), &c.project)
	settle(c.Tester)
	c.click("Send now")
	c.wantRequest("third")
	c.finish(nil)
	c.idle()
}

func TestAnAutomaticSendLeavesTheReaderInPlace(t *testing.T) {
	c := newChatTest(t)
	conversation := c.space.agent.conversation()
	conversation.Messages = []agentchat.Message{{Role: agentchat.RoleAgent, Text: strings.Repeat("Earlier work.\n\n", 90)}}
	c.send("first")
	c.request()
	c.send("second")
	settle(c.Tester)
	conversation.chat.Scroll.ScrollTo(0, 200)
	settle(c.Tester)
	c.finish(nil)
	c.request()
	settle(c.Tester)
	settle(c.Tester)
	if y := conversation.chat.Scroll.Y(); y != 200 {
		t.Fatalf("the transcript moved to %v", y)
	}
}

func TestALateEventStaysOutOfTheNextTurn(t *testing.T) {
	c := newChatTest(t)
	c.send("first")
	first := c.request()
	c.send("second")
	c.finish(nil)
	second := c.request()
	first.OnEvent(agent.Event{Text: "late", NewMessage: true})
	second.OnEvent(agent.Event{Text: "on time", NewMessage: true})
	settleUntil(t, c.Tester, func() bool { return len(c.space.agent.turn.Steps) > 0 })
	if steps := c.space.agent.turn.Steps; len(steps) != 1 || steps[0].Text != "on time" {
		t.Fatalf("steps %+v", steps)
	}
}

func TestTextGoesOnAfterAPlanIsCleared(t *testing.T) {
	for _, reopened := range []bool{false, true} {
		c := newChatTest(t)
		c.send("first")
		req := c.request()
		req.OnEvent(agent.Event{Text: "Looking at", NewMessage: true})
		settleUntil(t, c.Tester, func() bool { return c.HasText("Looking at") })
		req.OnEvent(agent.Event{Plan: []agent.PlanEntry{{Content: "Measure", Status: agent.PlanPending}}})
		settleUntil(t, c.Tester, func() bool { return c.HasText("Measure") })
		if reopened {
			c.space.agent.historyOpen = true
			settle(c.Tester)
			c.space.agent.historyOpen = false
			settle(c.Tester)
		}
		req.OnEvent(agent.Event{Plan: []agent.PlanEntry{}})
		req.OnEvent(agent.Event{Text: " the header"})
		settleUntil(t, c.Tester, func() bool { return c.HasText("Looking at the header") })
	}
}

func TestNotifiesWhenTheNextMessageCannotBeSent(t *testing.T) {
	c := newChatTest(t)
	sent := fakeNotifications(c.a.cv.sh, true)
	c.send("first")
	c.request()
	c.send("second")
	notes := writeAttachmentFile(t, "notes.md", []byte("Use teal"))
	c.space.agent.attachFiles(c.post, []string{notes})
	settleUntil(t, c.Tester, func() bool { return len(c.space.agent.preparing) == 0 && c.HasText("notes.md") })
	c.send("third")
	if err := os.Remove(notes); err != nil {
		t.Fatal(err)
	}
	c.finish(nil)
	c.request()
	if len(*sent) != 0 {
		t.Fatalf("notified while messages are being sent: %+v", *sent)
	}
	c.finish(nil)
	c.idle()
	if len(*sent) != 1 || !c.HasText("Not sent") {
		t.Fatalf("notifications %+v: %v", *sent, c.Texts())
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
	if c.a.panel().prompt != "second" || len(c.a.agentSelection()) != 1 || c.HasText("Queued") || !c.Focused("Message to agent") {
		t.Fatalf("editing gave %q with %d layers: %v", c.a.panel().prompt, len(c.a.agentSelection()), c.Texts())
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
		c.a.panel().attachFiles(c.a.cv.runOnMain, []string{notes})
		settleUntil(t, c.Tester, func() bool { return len(c.a.panel().preparing) == 0 && c.HasText("notes.md") })
	}
	attach()
	if err := os.Remove(notes); err != nil {
		t.Fatal(err)
	}
	c.send("match the notes")
	c.idle()
	if c.a.panel().prompt != "match the notes" || len(c.a.panel().attachments) != 1 || len(c.a.panel().conversation().Messages) != 0 || !c.HasText(c.a.panel().notice) {
		t.Fatalf("draft %q, notice %q: %v", c.a.panel().prompt, c.a.panel().notice, c.Texts())
	}

	// A queued one goes back to the queue.
	c.a.panel().clearDraft()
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
	if len(c.started) != 0 || c.a.panel().notice == "" || len(c.a.panel().conversation().Messages) != 2 {
		t.Fatalf("notice %q, %d messages: %v", c.a.panel().notice, len(c.a.panel().conversation().Messages), c.Texts())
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
	if c.a.panel().prompt != "match @brief.md " || c.a.panel().mentionMenuOpen() {
		t.Fatalf("prompt %q, menu %v", c.a.panel().prompt, c.Texts())
	}
	c.Key(0, ui.KeyEnter)
	if req := c.request(); !strings.Contains(req.Prompt, "Teal") {
		t.Fatalf("the file did not go along: %s", req.Prompt)
	}
	c.finish(nil)
	c.idle()
}
