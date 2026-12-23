package editor

import (
	"blueline/internal/agentchat"
	"blueline/internal/ble"
	"testing"
	"time"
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
