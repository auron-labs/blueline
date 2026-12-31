package editor

import (
	"blueline/internal/agentchat"
	"blueline/internal/ble"
	"blueline/internal/poll"
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/auron-labs/mygo"
)

func savedConversation(t *testing.T, dir, request string) *agentchat.Conversation {
	t.Helper()
	c := &agentchat.Conversation{ID: agentchat.NewID(), Dir: dir, Created: time.Now(), Messages: []agentchat.Message{
		{Role: agentchat.RolePerson, Text: request},
		{Role: agentchat.RoleAgent, Text: "Partway there", Ended: agentchat.Failed, Error: "boom"},
	}}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestConversationMenuSwitchesAndRemoves(t *testing.T) {
	dir := t.TempDir()
	first := savedConversation(t, dir, "Design a sign-in screen")
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	a.agent.conversations = loadConversations(dir)
	a.agent.selected = first.ID
	tt := newTester(func() { a.agentView() }, 300, 720)
	if !tt.HasText("Design a sign-in screen") || !tt.HasText("no such node") && !tt.HasText("Partway there") {
		t.Fatalf("transcript missing: %v", tt.Texts())
	}

	if err := tt.Click("New conversation"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("Partway there") {
		t.Fatal("new conversation shows the old transcript")
	}
	if err := tt.Click("Agent conversations"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Open conversation Design a sign-in screen"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Partway there") {
		t.Fatal("conversation did not reopen")
	}

	if err := tt.Click("Agent conversations"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Remove conversation Design a sign-in screen"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("Partway there") || !tt.HasText("Design with your agent") {
		t.Fatal("removing the current conversation did not leave an empty panel")
	}
	conversationFiles.wait()
	if left := loadConversations(dir); len(left) != 0 {
		t.Fatalf("removed conversation still saved: %d", len(left))
	}
}

func TestConversationAge(t *testing.T) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.Local)
	for _, tc := range []struct {
		at   time.Time
		want string
	}{
		{now.Add(-10 * time.Second), "now"},
		{now.Add(-12 * time.Minute), "12m"},
		{now.Add(-3 * time.Hour), "3h"},
		{now.Add(-48 * time.Hour), "2d"},
		{time.Date(2026, 11, 9, 12, 0, 0, 0, time.Local), "Nov 9"},
		{time.Date(2025, 11, 9, 12, 0, 0, 0, time.Local), "Nov 9, 2025"},
	} {
		if got := conversationAge(tc.at, now); got != tc.want {
			t.Errorf("%v: got %q, want %q", tc.at, got, tc.want)
		}
	}
}

func TestRelativeTime(t *testing.T) {
	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	for age, want := range map[time.Duration]string{10 * time.Second: "just now", 5 * time.Minute: "5m ago", 3 * time.Hour: "3h ago", 48 * time.Hour: "2d ago"} {
		if got := relativeTime(now.Add(-age), now); got != want {
			t.Errorf("%v: got %q, want %q", age, got, want)
		}
	}
}

func TestConversationKeepsItsAgentSessionAcrossRestarts(t *testing.T) {
	dir := t.TempDir()
	c := savedConversation(t, dir, "Design a sign-in screen")
	c.Session, c.SessionProvider = "session-1", "Claude Code · ACP"
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}

	loaded := loadConversations(dir)
	if len(loaded) != 1 {
		t.Fatalf("loaded %d conversations", len(loaded))
	}
	if got := loaded[0].SessionFor("Claude Code · ACP"); got != "session-1" {
		t.Fatalf("session after restart = %q", got)
	}
	if got := loaded[0].SessionFor("Codex · CLI"); got != "" {
		t.Fatalf("another agent was handed the session %q it cannot resume", got)
	}
	if first, second := loaded[0].turnToken(), loaded[0].turnToken(); first == "" || first != second {
		t.Fatalf("turn token must be stable for a kept session: %q %q", first, second)
	}
}

func TestSavedConversationsLoadBehindThePanel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Home.ble")
	a := &editorApp{cv: newCanvas(ble.NewDocument()), doc: &stubDocument{state: mygo.DocumentState{Name: "Home.ble", Path: path}}, nav: editorNavigation{path: path}}
	saved := savedConversation(t, a.agentHistoryDir(), "Design a sign-in screen")
	// Hold the reading back, as a slow disk would.
	release := make(chan struct{})
	conversationFiles.queue(nil, "test", func() func() { <-release; return nil })
	tt := newTester(func() { a.agentView() }, 300, 720)
	if !tt.HasText("Design with your agent") {
		t.Fatalf("the panel waits for the saved conversations: %v", tt.Texts())
	}
	if err := tt.Click("Agent conversations"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Loading conversations") || tt.HasText("sign-in") {
		t.Fatalf("while loading: %v", tt.Texts())
	}
	close(release)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := poll.Until(ctx, time.Millisecond, func() bool {
		tt.Frame()
		return !a.agent.loadingHistory
	}); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if tt.HasText("Loading conversations") {
		t.Fatal("still loading")
	}
	if err := tt.Click("Open conversation " + saved.Title()); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Partway there") {
		t.Fatalf("the loaded conversation does not open: %v", tt.Texts())
	}
}

func TestConversationsAreSavedAsTheyWereInOrder(t *testing.T) {
	dir := t.TempDir()
	c := &agentConversation{ID: agentchat.NewID(), Dir: dir, Messages: []agentchat.Message{{Role: agentchat.RolePerson, Text: "one"}}}
	p := &agentPanel{scope: dir, conversations: []*agentConversation{c}, selected: c.ID}
	release := make(chan struct{})
	conversationFiles.queue(nil, "test", func() func() { <-release; return nil })
	saveConversation(t.Context(), c)
	c.Messages = append(c.Messages, agentchat.Message{Role: agentchat.RoleAgent, Text: "two"})
	saveConversation(t.Context(), c)
	c.Messages[1].Text = "changed after the save"
	close(release)
	conversationFiles.wait()
	loaded := loadConversations(dir)
	if len(loaded) != 1 || len(loaded[0].Messages) != 2 || loaded[0].Messages[1].Text != "two" {
		t.Fatalf("saved %+v", loaded)
	}
	saveConversation(t.Context(), c)
	posted := make(chan func(), 1)
	p.removeConversation(func(fn func()) { posted <- fn }, c.ID)
	conversationFiles.wait()
	if left := loadConversations(dir); len(left) != 0 {
		t.Fatal("a save queued before the removal brought the conversation back")
	}
}

func TestAConversationKeepsItsPlaceAndOffersAWayToTheEnd(t *testing.T) {
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	reply := strings.Repeat("Earlier work.\n\n", 60)
	long := &agentConversation{ID: "long", Messages: []agentchat.Message{{Role: agentchat.RolePerson, Text: "Long one"}, {Role: agentchat.RoleAgent, Text: reply}}}
	other := &agentConversation{ID: "other", Messages: []agentchat.Message{{Role: agentchat.RolePerson, Text: "Other one"}, {Role: agentchat.RoleAgent, Text: reply}}}
	a.agent.conversations, a.agent.selected = []*agentConversation{long, other}, "long"
	tt := newTester(func() { a.agentView() }, 300, 720)
	settle(tt)
	const jump = "Jump to the latest message"
	if _, ok := tt.Find(jump); ok || !long.chat.AtLatest() {
		t.Fatal("the conversation does not open at its end")
	}
	long.chat.Scroll.ScrollTo(0, 200)
	settle(tt)
	settle(tt)
	open := func(title string) {
		t.Helper()
		for _, label := range []string{"Agent conversations", "Open conversation " + title} {
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
		}
		settle(tt)
		settle(tt)
	}
	open("Other one")
	open("Long one")
	if y := long.chat.Scroll.Y(); y != 200 {
		t.Fatalf("reopened at %v", y)
	}
	if err := tt.Click(jump); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	settle(tt)
	if _, ok := tt.Find(jump); ok || !long.chat.AtLatest() {
		t.Fatal("the button did not lead to the end")
	}
}
