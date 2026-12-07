package editor

import (
	"blueline/internal/agent"
	"blueline/internal/ble"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/auron-labs/mygo/ui"
)

func savedConversation(t *testing.T, dir, request string, age time.Duration) *agentConversation {
	t.Helper()
	at := time.Now().Add(-age)
	c := &agentConversation{id: newConversationID(), dir: dir, created: at, messages: []agentMessage{
		{Role: "You", Text: request + "\nReference: gone.png"},
		{Role: "Agent", Text: "Partway there", ended: endFailed, endErr: "boom", Steps: []agentStep{
			{text: "Looking"},
			{call: &agent.Call{ID: "1", Name: "execute", Description: "Recolour", Status: agent.ToolFailed, Error: "no such node"}},
		}},
	}}
	c.save(context.Background())
	c.updated = at
	c.save(context.Background())
	return c
}

func TestSavedConversationsReopenWithTranscriptAndSkipCorruptFiles(t *testing.T) {
	dir := t.TempDir()
	older := savedConversation(t, dir, "Design a sign-in screen", time.Hour)
	newer := savedConversation(t, dir, "Add a dashboard", time.Minute)
	if err := os.WriteFile(filepath.Join(dir, "0123456789abcdef.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}

	loaded := loadConversations(dir)
	if len(loaded) != 2 {
		t.Fatalf("loaded %d conversations, want the 2 readable ones", len(loaded))
	}
	var got *agentConversation
	for _, c := range loaded {
		if c.id == older.id {
			got = c
		}
	}
	if got == nil || got.title() != "Design a sign-in screen" {
		t.Fatalf("older conversation not restored: %+v", got)
	}
	steps := got.messages[1].Steps
	if len(steps) != 2 || steps[0].text != "Looking" || steps[1].call.Status != agent.ToolFailed || steps[1].call.Error != "no such node" {
		t.Fatalf("tool rows not restored: %+v", steps)
	}
	if newer.title() != "Add a dashboard" {
		t.Fatalf("title %q", newer.title())
	}
}

func TestConversationMenuSwitchesAndRemoves(t *testing.T) {
	dir := t.TempDir()
	first := savedConversation(t, dir, "Design a sign-in screen", time.Hour)
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	a.agent.conversations = loadConversations(dir)
	a.agent.selected = first.id
	tt := ui.NewTester(func(c *ui.Context) { applyAppearance(c); a.agentView(c) }, 300, 720)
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

func TestConversationKeepsTimesAndThoughts(t *testing.T) {
	dir := t.TempDir()
	sent := time.Date(2026, time.March, 4, 15, 6, 0, 0, time.Local)
	c := &agentConversation{id: newConversationID(), dir: dir, created: time.Now(), messages: []agentMessage{
		{Role: "You", Text: "Add a settings page"},
		{Role: "Agent", Text: "Done.", at: sent, took: 72 * time.Second, Steps: []agentStep{
			{text: "Reuse the sidebar.", thought: true, took: 6 * time.Second},
			{call: &agent.Call{ID: "1", Name: "execute", Detail: "Settings.ble", Status: agent.ToolDone}},
		}},
	}}
	c.save(context.Background())
	loaded := loadConversations(dir)
	if len(loaded) != 1 {
		t.Fatalf("loaded %d conversations", len(loaded))
	}
	reply := loaded[0].messages[1]
	if reply.took != 72*time.Second || !reply.Steps[0].thought || reply.Steps[0].took != 6*time.Second || reply.Steps[1].call.Detail != "Settings.ble" {
		t.Fatalf("reply=%+v", reply)
	}
	if !reply.at.Equal(sent) || !loaded[0].messages[0].at.IsZero() {
		t.Fatalf("message times: reply %v, untimed %v", reply.at, loaded[0].messages[0].at)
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
	c := savedConversation(t, dir, "Design a sign-in screen", time.Minute)
	c.session, c.sessionProvider = "session-1", "Claude Code · ACP"
	c.save(context.Background())

	loaded := loadConversations(dir)
	if len(loaded) != 1 {
		t.Fatalf("loaded %d conversations", len(loaded))
	}
	if got := loaded[0].sessionFor("Claude Code · ACP"); got != "session-1" {
		t.Fatalf("session after restart = %q", got)
	}
	if got := loaded[0].sessionFor("Codex · CLI"); got != "" {
		t.Fatalf("another agent was handed the session %q it cannot resume", got)
	}
	if first, second := loaded[0].turnToken(), loaded[0].turnToken(); first == "" || first != second {
		t.Fatalf("turn token must be stable for a kept session: %q %q", first, second)
	}
}

func TestSavedConversationKeepsPlanNoticePermissionUsageAndEnding(t *testing.T) {
	dir := t.TempDir()
	c := &agentConversation{id: newConversationID(), dir: dir, created: time.Now(), messages: []agentMessage{
		{Role: "You", Text: "Go"},
		{Role: "Agent", ended: endFailed, endErr: "boom", usage: agent.Usage{InputTokens: 3, Cost: 0.25, Currency: "USD"}, Steps: []agentStep{
			{plan: []agent.PlanEntry{{Content: "Draw", Status: "in_progress"}}},
			{notice: &agent.Notice{Kind: agent.NoticeRetry, Text: "Retrying"}},
			{permission: &agentPermissionTrace{Title: "Run ls", Detail: "ls", Parent: "t1", Decision: agent.AllowAlways}},
		}},
	}}
	c.save(context.Background())
	got := loadConversations(dir)[0].messages[1]
	if got.ended != endFailed || got.endErr != "boom" || got.usage != c.messages[1].usage || len(got.Steps) != 3 ||
		got.Steps[0].plan[0].Content != "Draw" || got.Steps[1].notice.Text != "Retrying" || *got.Steps[2].permission != *c.messages[1].Steps[2].permission {
		t.Fatalf("restored %+v", got)
	}
}

func TestOldSavedConversationsStillLoad(t *testing.T) {
	dir := t.TempDir()
	old := `{"created":"2025-01-02T03:04:05Z","updated":"2025-01-02T03:04:05Z","messages":[` +
		`{"role":"You","text":"Hi"},` +
		`{"role":"Agent","text":"Stopped before finishing.","took":1000000000,"steps":[{"text":"Looking"},{"thought":true,"text":"hm"},{"call":{"id":"1","name":"execute","status":"done"}}]}]}`
	if !json.Valid([]byte(old)) {
		t.Fatal("bad fixture")
	}
	if err := os.WriteFile(filepath.Join(dir, "0123456789abcdef.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded := loadConversations(dir)
	if len(loaded) != 1 {
		t.Fatalf("loaded %d", len(loaded))
	}
	reply := loaded[0].messages[1]
	if reply.Text != "Stopped before finishing." || reply.ended != "" || reply.usage != (agent.Usage{}) || len(reply.Steps) != 3 ||
		reply.Steps[0].meta() || reply.Steps[2].call.Name != "execute" {
		t.Fatalf("old conversation changed: %+v", reply)
	}
}
