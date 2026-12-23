package agentchat

import (
	"blueline/internal/agent"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func savedConversation(t *testing.T, dir, request string, age time.Duration) *Conversation {
	t.Helper()
	at := time.Now().Add(-age)
	c := &Conversation{ID: NewID(), Dir: dir, Created: at, Messages: []Message{
		{Role: RolePerson, Text: request + "\nReference: gone.png"},
		{Role: RoleAgent, Text: "Partway there", Ended: Failed, Error: "boom", Steps: []Step{
			{Text: "Looking"},
			{Call: &agent.Call{ID: "1", Name: "execute", Description: "Recolour", Status: agent.ToolFailed, Error: "no such node"}},
		}},
	}}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSavedConversationsReopenWithTranscriptAndSkipCorruptFiles(t *testing.T) {
	dir := t.TempDir()
	older := savedConversation(t, dir, "Design a sign-in screen", time.Hour)
	newer := savedConversation(t, dir, "Add a dashboard", time.Minute)
	if err := os.WriteFile(filepath.Join(dir, "0123456789abcdef.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}

	loaded, err := Load(dir)
	if err == nil || !strings.Contains(err.Error(), "0123456789abcdef.json") {
		t.Fatalf("the unreadable file is not reported: %v", err)
	}
	if len(loaded) != 2 {
		t.Fatalf("loaded %d conversations, want the 2 readable ones", len(loaded))
	}
	var got *Conversation
	for _, c := range loaded {
		if c.ID == older.ID {
			got = c
		}
	}
	if got == nil || got.Title() != "Design a sign-in screen" {
		t.Fatalf("older conversation not restored: %+v", got)
	}
	steps := got.Messages[1].Steps
	if len(steps) != 2 || steps[0].Text != "Looking" || steps[1].Call.Status != agent.ToolFailed || steps[1].Call.Error != "no such node" {
		t.Fatalf("tool rows not restored: %+v", steps)
	}
	if newer.Title() != "Add a dashboard" {
		t.Fatalf("title %q", newer.Title())
	}
}

func TestConversationKeepsTimesAndThoughts(t *testing.T) {
	dir := t.TempDir()
	sent := time.Date(2026, time.March, 4, 15, 6, 0, 0, time.Local)
	c := &Conversation{ID: NewID(), Dir: dir, Created: time.Now(), Messages: []Message{
		{Role: RolePerson, Text: "Add a settings page"},
		{Role: RoleAgent, Text: "Done.", At: sent, Took: 72 * time.Second, Steps: []Step{
			{Text: "Reuse the sidebar.", Thought: true, Took: 6 * time.Second},
			{Call: &agent.Call{ID: "1", Name: "execute", Detail: "Settings.ble", Status: agent.ToolDone}},
		}},
	}}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	loaded := mustLoad(t, dir)
	if len(loaded) != 1 {
		t.Fatalf("loaded %d conversations", len(loaded))
	}
	reply := loaded[0].Messages[1]
	if reply.Took != 72*time.Second || !reply.Steps[0].Thought || reply.Steps[0].Took != 6*time.Second || reply.Steps[1].Call.Detail != "Settings.ble" {
		t.Fatalf("reply=%+v", reply)
	}
	if !reply.At.Equal(sent) || !loaded[0].Messages[0].At.IsZero() {
		t.Fatalf("message times: reply %v, untimed %v", reply.At, loaded[0].Messages[0].At)
	}
}

func TestSavedConversationKeepsPlanNoticePermissionUsageAndEnding(t *testing.T) {
	dir := t.TempDir()
	c := &Conversation{ID: NewID(), Dir: dir, Created: time.Now(), Messages: []Message{
		{Role: RolePerson, Text: "Go"},
		{Role: RoleAgent, Ended: Failed, Error: "boom", Usage: agent.Usage{InputTokens: 3, Cost: 0.25, Currency: "USD"}, Steps: []Step{
			{Plan: []agent.PlanEntry{{Content: "Draw", Status: "in_progress"}}},
			{Notice: &agent.Notice{Kind: agent.NoticeRetry, Text: "Retrying"}},
			{Permission: &PermissionTrace{Title: "Run ls", Detail: "ls", Parent: "t1", Decision: agent.AllowTurn}},
		}},
	}}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	got := mustLoad(t, dir)[0].Messages[1]
	if got.Ended != Failed || got.Error != "boom" || got.Usage != c.Messages[1].Usage || len(got.Steps) != 3 ||
		got.Steps[0].Plan[0].Content != "Draw" || got.Steps[1].Notice.Text != "Retrying" || *got.Steps[2].Permission != *c.Messages[1].Steps[2].Permission {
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
	loaded := mustLoad(t, dir)
	if len(loaded) != 1 {
		t.Fatalf("loaded %d", len(loaded))
	}
	reply := loaded[0].Messages[1]
	if reply.Text != "Stopped before finishing." || reply.Ended != "" || reply.Usage != (agent.Usage{}) || len(reply.Steps) != 3 ||
		reply.Steps[0].Meta() || reply.Steps[2].Call.Name != "execute" {
		t.Fatalf("old conversation changed: %+v", reply)
	}
}

func mustLoad(t *testing.T, dir string) []*Conversation {
	t.Helper()
	loaded, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return loaded
}
