package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	acp "github.com/caelis-labs/acp-go-sdk"
)

func TestWorkDirIsTheGitRootOfTheProject(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "apps", "web")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := WorkDir(project); got != project {
		t.Fatalf("without a repository the project is the work dir, got %q", got)
	}
	// .git is a file in worktrees and submodules.
	if err := os.WriteFile(filepath.Join(root, ".git"), []byte("gitdir: elsewhere"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := WorkDir(project); got != root {
		t.Fatalf("WorkDir = %q, want the repository root %q", got, root)
	}
	if err := os.Mkdir(filepath.Join(project, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := WorkDir(project); got != project {
		t.Fatalf("the nearest repository wins, got %q", got)
	}
}

func TestSessionMetaNamesEveryToolExplicitly(t *testing.T) {
	req := Request{Instructions: "Be a designer.", Tools: ToolServer{Tools: []string{"execute", "save"}}}
	meta, err := sessionMeta(req, true)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		ClaudeCode struct {
			Options struct {
				Tools        []string `json:"tools"`
				AllowedTools []string `json:"allowedTools"`
			} `json:"options"`
		} `json:"claudeCode"`
		SystemPrompt struct {
			Append string `json:"append"`
		} `json:"systemPrompt"`
	}
	raw, _ := json.Marshal(meta)
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	options := got.ClaudeCode.Options
	if strings.Join(options.Tools, " ") != "Read Grep Glob ToolSearch" {
		t.Errorf("built-in tools = %v; none may write or run commands", options.Tools)
	}
	if strings.Join(options.AllowedTools, " ") != "mcp__blueline__execute mcp__blueline__save" {
		t.Errorf("allowed tools = %v", options.AllowedTools)
	}
	if got.SystemPrompt.Append != "Be a designer." {
		t.Errorf("system prompt = %q", got.SystemPrompt.Append)
	}
	other, _ := sessionMeta(req, false)
	if _, ok := other["systemPrompt"]; ok {
		t.Error("an agent that is not Claude Code was given a system prompt it would ignore")
	}
}

func TestRestrictedModeNeverPicksTheUsersOwn(t *testing.T) {
	modes := func(ids ...string) *acp.SessionModeState {
		state := &acp.SessionModeState{}
		for _, id := range ids {
			state.AvailableModes = append(state.AvailableModes, acp.SessionMode{Id: acp.SessionModeId(id)})
		}
		return state
	}
	for _, tc := range []struct {
		name  string
		modes *acp.SessionModeState
		want  string
	}{
		{"claude code", modes("auto", "default", "acceptEdits", "plan"), "default"},
		{"read-only preferred", modes("default", "read-only"), "read-only"},
		{"neither offered", modes("auto", "plan"), ""},
		{"no modes", nil, ""},
	} {
		if got, _ := restrictedMode(tc.modes); string(got) != tc.want {
			t.Errorf("%s: mode = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestPromptTextForFirstAndLaterTurns(t *testing.T) {
	req := Request{Instructions: "RULES", History: "Previous conversation:\n[]\n", Prompt: "Current design: a\nUser request:\ngo"}
	for _, tc := range []struct {
		name                            string
		remembers, instructionsInPrompt bool
		want                            string
	}{
		{"new session", false, true, "RULES\n\nPrevious conversation:\n[]\nCurrent design: a\nUser request:\ngo"},
		{"new session with a system prompt", false, false, "Previous conversation:\n[]\nCurrent design: a\nUser request:\ngo"},
		{"remembering session", true, true, "Current design: a\nUser request:\ngo"},
	} {
		if got := req.text(tc.remembers, tc.instructionsInPrompt); got != tc.want {
			t.Errorf("%s:\n%q\nwant\n%q", tc.name, got, tc.want)
		}
	}
}

func keptRequest(t *testing.T, key, prompt string) Request {
	req := testRequest(t, prompt)
	req.Conversation, req.Instructions = key, "Be a designer."
	req.Tools.Tools = []string{"execute", "save"}
	return req
}

func TestKeptSessionServesLaterTurnsWithoutHistory(t *testing.T) {
	provider := fakeACPAgent(t, "kept")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	key := t.Name()
	t.Cleanup(func() { CloseSession(key) })
	req := keptRequest(t, key, "A real request")
	req.History = "HISTORY "
	var reported []string
	req.OnSession = func(id string) { reported = append(reported, id) }

	first, err := provider.Run(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if first != "prompt 1 new=1 resumed=false: HISTORY A real request" {
		t.Fatalf("first turn = %q", first)
	}
	req.Prompt, req.History, req.SessionID = "A real request again", "HISTORY ", "test"
	second, err := provider.Run(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if second != "prompt 2 new=1 resumed=false: A real request again" {
		t.Fatalf("a later turn must reuse the process and send only the request, got %q", second)
	}
	if len(reported) != 1 || reported[0] != "test" {
		t.Fatalf("session reported %v; only a new ID is reported", reported)
	}
}

func TestSessionIsResumedByIDWhenNoLiveOneExists(t *testing.T) {
	provider := fakeACPAgent(t, "kept")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	key := t.Name()
	t.Cleanup(func() { CloseSession(key) })
	req := keptRequest(t, key, "A real request")
	req.SessionID, req.History = "test", "HISTORY "
	got, err := provider.Run(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if got != "prompt 1 new=0 resumed=true: A real request" {
		t.Fatalf("a resumed session already has the conversation, got %q", got)
	}
	// An ID the agent does not know starts a new session that is told the history.
	CloseSession(key)
	req.SessionID = "unknown"
	got, err = provider.Run(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if got != "prompt 1 new=1 resumed=false: HISTORY A real request" {
		t.Fatalf("a failed resume must fall back to history, got %q", got)
	}
}

func TestKeptSessionEndsWhenTheModelChangesOrItIsClosed(t *testing.T) {
	provider := fakeACPAgent(t, "kept")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	key := t.Name()
	t.Cleanup(func() { CloseSession(key) })
	req := keptRequest(t, key, "A real request")
	if _, err := provider.Run(ctx, req); err != nil {
		t.Fatal(err)
	}
	req.Model = "other"
	got, err := provider.Run(ctx, req)
	if err != nil || !strings.HasPrefix(got, "prompt 1 ") {
		t.Fatalf("a different model needs a new process: %q, %v", got, err)
	}
	CloseSession(key)
	sessions.Lock()
	_, kept := sessions.kept[key]
	sessions.Unlock()
	if kept {
		t.Fatal("closed session is still kept")
	}
}

func TestIdleSessionExpires(t *testing.T) {
	provider := fakeACPAgent(t, "kept")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	old := idleTimeout
	idleTimeout = 50 * time.Millisecond
	t.Cleanup(func() { idleTimeout = old })
	key := t.Name()
	t.Cleanup(func() { CloseSession(key) })
	if _, err := provider.Run(ctx, keptRequest(t, key, "A real request")); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		sessions.Lock()
		_, kept := sessions.kept[key]
		sessions.Unlock()
		if !kept {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("idle session was not ended")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
