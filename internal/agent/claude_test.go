package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeClaude is a `claude` executable that re-runs the test binary as the
// helper below. Its command lines are appended to the returned log file.
func fakeClaude(t *testing.T, mode string) (Provider, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("executable fixture is a shell script")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "claude")
	script := fmt.Sprintf("#!/bin/sh\nexec %q -test.run='^TestClaudeHelperProcess$' -- \"$@\"\n", self)
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "argv.log")
	t.Setenv("BLUELINE_TEST_CLAUDE", mode)
	t.Setenv("BLUELINE_TEST_CLAUDE_LOG", log)
	return Provider{Name: claudeProviderName, executable: path, claude: true}, log
}

func claudeLaunches(t *testing.T, log string) [][]string {
	t.Helper()
	f, err := os.Open(log)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	var launches [][]string
	scanner := bufio.NewScanner(f)
	scanner.Buffer(nil, 1<<20)
	for scanner.Scan() {
		var argv []string
		if err := json.Unmarshal(scanner.Bytes(), &argv); err != nil {
			t.Fatal(err)
		}
		launches = append(launches, argv)
	}
	return launches
}

func flagValue(argv []string, flag string) (string, bool) {
	i := slices.Index(argv, flag)
	if i < 0 || i+1 >= len(argv) {
		return "", false
	}
	return argv[i+1], true
}

func claudeTestRequest(t *testing.T, key, prompt string) Request {
	req := keptRequest(t, key, prompt)
	t.Cleanup(func() { CloseSession(key) })
	return req
}

func TestClaudeCommandLine(t *testing.T) {
	provider, log := fakeClaude(t, "echo")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req := claudeTestRequest(t, t.Name(), "hello")
	req.Model, req.Effort = "haiku", "low"
	var saved []string
	req.OnSession = func(id string) { saved = append(saved, id) }
	if _, err := provider.Run(ctx, req); err != nil {
		t.Fatal(err)
	}
	argv := claudeLaunches(t, log)[0]
	for _, bad := range []string{"--dangerously-skip-permissions", "--allow-dangerously-skip-permissions", "--permission-prompt-tool", "--resume", "bypassPermissions"} {
		if slices.Contains(argv, bad) {
			t.Errorf("argv contains %s: %v", bad, argv)
		}
	}
	for flag, want := range map[string]string{
		"--permission-mode": "manual", "--permission-prompts": "none", "--setting-sources": "", "--tools": "Read,Grep,Glob,ToolSearch,Task",
		"--allowedTools": "mcp__blueline__execute,mcp__blueline__save", "--append-system-prompt": "Be a designer.",
		"--input-format": "stream-json", "--output-format": "stream-json", "--model": "haiku", "--effort": "low",
	} {
		if got, ok := flagValue(argv, flag); !ok || got != want {
			t.Errorf("%s = %q (present %v), want %q", flag, got, ok, want)
		}
	}
	for _, flag := range []string{"-p", "--verbose", "--include-partial-messages", "--strict-mcp-config"} {
		if !slices.Contains(argv, flag) {
			t.Errorf("argv lacks %s", flag)
		}
	}
	var config struct {
		Servers map[string]struct {
			Type    string            `json:"type"`
			Command string            `json:"command"`
			Args    []string          `json:"args"`
			Env     map[string]string `json:"env"`
		} `json:"mcpServers"`
	}
	raw, _ := flagValue(argv, "--mcp-config")
	if err := json.Unmarshal([]byte(raw), &config); err != nil {
		t.Fatal(err)
	}
	server := config.Servers["blueline"]
	if len(config.Servers) != 1 || server.Type != "stdio" || server.Command != "/opt/blueline" || server.Args[0] != "mcp" || server.Env["BLUELINE_AGENT_TURN"] != "turn-1" {
		t.Errorf("mcp config = %s", raw)
	}
	id, _ := flagValue(argv, "--session-id")
	if len(id) != 36 || len(saved) != 1 || saved[0] != id {
		t.Errorf("session id %q, saved %v", id, saved)
	}
}

func TestClaudeAnswersUnsolicitedControlRequests(t *testing.T) {
	provider, _ := fakeClaude(t, "control")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	got, err := provider.Run(ctx, claudeTestRequest(t, t.Name(), "hello"))
	if err != nil || got != "turn 1: error:req-1:not supported by this host images=0" {
		t.Fatalf("reply = %q, %v", got, err)
	}
}

func TestClaudeCapsTheCompactWindowUnlessThePersonSetsOne(t *testing.T) {
	for _, tc := range []struct{ name, set, want string }{
		{"default", "", "200000"},
		{"theirs", "300000", "300000"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider, _ := fakeClaude(t, "echo")
			if tc.set != "" {
				t.Setenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW", tc.set)
			} else {
				// t.Setenv restores the person's own value after the test.
				t.Setenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW", "")
				if err := os.Unsetenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW"); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			got, err := provider.Run(ctx, claudeTestRequest(t, t.Name(), "COMPACT_WINDOW"))
			if want := "turn 1: " + tc.want + " images=0"; err != nil || got != want {
				t.Fatalf("got %q, %v; want %q", got, err, want)
			}
		})
	}
}

func TestClaudeDisablesAutoMemoryEvenWhenTheEnvironmentEnablesIt(t *testing.T) {
	provider, _ := fakeClaude(t, "echo")
	t.Setenv("CLAUDE_CODE_DISABLE_AUTO_MEMORY", "0")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	got, err := provider.Run(ctx, claudeTestRequest(t, t.Name(), "AUTO_MEMORY"))
	if err != nil || got != "turn 1: 1 images=0" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestClaudeKeptSessionAndResume(t *testing.T) {
	provider, log := fakeClaude(t, "echo")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	key := t.Name()
	req := claudeTestRequest(t, key, "first")
	req.History = "HISTORY "
	var saved []string
	req.OnSession = func(id string) { saved = append(saved, id) }
	got, err := provider.Run(ctx, req)
	if err != nil || got != "turn 1: HISTORY first images=0" {
		t.Fatalf("first turn = %q, %v", got, err)
	}
	req.Prompt, req.SessionID = "second", saved[0]
	got, err = provider.Run(ctx, req)
	if err != nil || got != "turn 2: second images=0" {
		t.Fatalf("a later turn goes to the same process with only the request, got %q, %v", got, err)
	}
	if n := len(claudeLaunches(t, log)); n != 1 || len(saved) != 1 {
		t.Fatalf("launches=%d saved=%v", n, saved)
	}
	// After a restart the saved session is resumed and is not told the history.
	CloseSession(key)
	req.Prompt = "third"
	got, err = provider.Run(ctx, req)
	if err != nil || got != "turn 1: third images=0" {
		t.Fatalf("resumed turn = %q, %v", got, err)
	}
	launches := claudeLaunches(t, log)
	if id, _ := flagValue(launches[1], "--resume"); id != saved[0] || slices.Contains(launches[1], "--session-id") {
		t.Fatalf("second process argv = %v", launches[1])
	}
	// A different model needs a new process.
	req.Model = "opus"
	if _, err := provider.Run(ctx, req); err != nil {
		t.Fatal(err)
	}
	if n := len(claudeLaunches(t, log)); n != 3 {
		t.Fatalf("launches=%d, want 3", n)
	}
}

func TestClaudeFallsBackToHistoryWhenResumeFails(t *testing.T) {
	provider, log := fakeClaude(t, "noresume")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req := claudeTestRequest(t, t.Name(), "again")
	req.SessionID, req.History = "11111111-1111-4111-8111-111111111111", "HISTORY "
	var saved []string
	req.OnSession = func(id string) { saved = append(saved, id) }
	got, err := provider.Run(ctx, req)
	if err != nil || got != "turn 1: HISTORY again images=0" {
		t.Fatalf("got %q, %v", got, err)
	}
	launches := claudeLaunches(t, log)
	if len(launches) != 2 || !slices.Contains(launches[1], "--session-id") || len(saved) != 1 || saved[0] == req.SessionID {
		t.Fatalf("launches=%v saved=%v", launches, saved)
	}
}

func TestClaudeSendsImagesAndReportsActivity(t *testing.T) {
	provider, _ := fakeClaude(t, "echo")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req := claudeTestRequest(t, t.Name(), "TOOL look")
	png := filepath.Join(t.TempDir(), "ref.png")
	// A 1x1 PNG.
	data := []byte{
		0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0x0d, 'I', 'H', 'D', 'R', 0, 0, 0, 1, 0, 0, 0, 1, 8, 6, 0, 0, 0, 0x1f, 0x15, 0xc4, 0x89,
		0, 0, 0, 0x0d, 'I', 'D', 'A', 'T', 0x78, 0x9c, 0x63, 0xf8, 0xff, 0xff, 0x3f, 0, 5, 0xfe, 2, 0xfe, 0xa7, 0x35, 0x81, 0x84, 0, 0, 0, 0, 'I', 'E', 'N', 'D', 0xae, 0x42, 0x60, 0x82,
	}
	if err := os.WriteFile(png, data, 0o600); err != nil {
		t.Fatal(err)
	}
	req.Images = []string{png}
	var events []Event
	req.OnEvent = func(e Event) { events = append(events, e) }
	got, err := provider.Run(ctx, req)
	if err != nil || got != "turn 1: TOOL look images=1" {
		t.Fatalf("got %q, %v", got, err)
	}
	var text string
	calls := map[string]Call{}
	var textSb219 strings.Builder
	for _, e := range events {
		textSb219.WriteString(e.Text)
		if e.Call != nil {
			calls[e.Call.ID] = *calls[e.Call.ID].Merge(*e.Call)
		}
	}
	text += textSb219.String()
	call := calls["toolu_1"]
	if text != "working" || call.Name != "mcp__blueline__execute" || call.Description != "Make it blue" || call.Status != ToolFailed || call.Error != "boom" || call.Label() != "Make it blue" {
		t.Fatalf("text=%q call=%+v", text, call)
	}
}

func TestClaudeResultErrorsAndStderr(t *testing.T) {
	provider, _ := fakeClaude(t, "error")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := provider.Run(ctx, claudeTestRequest(t, t.Name(), "hello"))
	if err == nil || !strings.Contains(err.Error(), "Not logged in") {
		t.Fatalf("error = %v", err)
	}
	provider, _ = fakeClaude(t, "crash")
	_, err = provider.Run(ctx, claudeTestRequest(t, t.Name()+"2", "hello"))
	if err == nil || !strings.Contains(err.Error(), "authentication failed") {
		t.Fatalf("a crash must carry the CLI's own diagnostics, got %v", err)
	}
}

func TestClaudeCancelInterruptsAndKeepsTheProcess(t *testing.T) {
	provider, log := fakeClaude(t, "slow")
	key := t.Name()
	req := claudeTestRequest(t, key, "slow one")
	var saved []string
	req.OnSession = func(id string) { saved = append(saved, id) }
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	req.OnEvent = func(Event) {
		select {
		case <-started:
		default:
			close(started)
			cancel()
		}
	}
	_, err := provider.Run(ctx, req)
	if err == nil || ctx.Err() == nil {
		t.Fatalf("cancelled turn error = %v", err)
	}
	if len(saved) != 1 {
		t.Fatalf("a cleanly stopped turn keeps its session ID, saved %v", saved)
	}
	req.OnEvent, req.Prompt, req.SessionID = nil, "next", saved[0]
	next, cancelNext := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelNext()
	got, err := provider.Run(next, req)
	if err != nil || got != "turn 2: next images=0" || len(claudeLaunches(t, log)) != 1 {
		t.Fatalf("after an interrupt the same process serves the next turn: %q, %v", got, err)
	}
}

func TestClaudeCancelKillsAProcessThatIgnoresTheInterrupt(t *testing.T) {
	old := claudeInterruptWait
	claudeInterruptWait = 200 * time.Millisecond
	t.Cleanup(func() { claudeInterruptWait = old })
	provider, log := fakeClaude(t, "stubborn")
	key := t.Name()
	req := claudeTestRequest(t, key, "slow one")
	var saved []string
	req.OnSession = func(id string) { saved = append(saved, id) }
	ctx, cancel := context.WithCancel(context.Background())
	req.OnEvent = func(Event) { cancel() }
	if _, err := provider.Run(ctx, req); err == nil {
		t.Fatal("cancelled turn succeeded")
	}
	if len(saved) != 0 {
		t.Fatalf("a killed process reports no session, saved %v", saved)
	}
	sessions.Lock()
	_, kept := sessions.kept[key]
	sessions.Unlock()
	if kept {
		t.Fatal("killed session is still kept")
	}
	// The fixture's "stubborn" process only hangs on prompts containing "slow".
	req.OnEvent, req.Prompt, req.SessionID = nil, "quick", "22222222-2222-4222-8222-222222222222"
	next, cancelNext := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelNext()
	if _, err := provider.Run(next, req); err != nil {
		t.Fatal(err)
	}
	launches := claudeLaunches(t, log)
	if id, _ := flagValue(launches[1], "--resume"); id != req.SessionID {
		t.Fatalf("next turn argv = %v", launches[1])
	}
}

func TestClaudeIdleSessionExpires(t *testing.T) {
	provider, _ := fakeClaude(t, "echo")
	old := idleTimeout
	idleTimeout = 50 * time.Millisecond
	t.Cleanup(func() { idleTimeout = old })
	key := t.Name()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := provider.Run(ctx, claudeTestRequest(t, key, "hi")); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		sessions.Lock()
		_, kept := sessions.kept[key]
		sessions.Unlock()
		if !kept {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("idle session was not ended")
		}
	}
}

func TestClaudeTurnReadsEvents(t *testing.T) {
	turn := &claudeTurn{}
	for _, line := range []string{
		`{"type":"system","subtype":"init","session_id":"abc"}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":" done "}]}}`,
	} {
		if turn.handle([]byte(line)) {
			t.Fatal("turn ended early")
		}
	}
	if !turn.handle([]byte(`{"type":"result","subtype":"success","is_error":false,"result":""}`)) || turn.reply != "done" || turn.sessionID != "abc" {
		t.Fatalf("turn = %+v", turn)
	}
	failed := &claudeTurn{}
	failed.handle([]byte(`{"type":"result","subtype":"error_max_turns","is_error":true,"errors":["too long"]}`))
	if failed.failure == nil || failed.failure.Error() != "too long" {
		t.Fatalf("failure = %v", failed.failure)
	}
}

func TestClaudeTurnReportsThinking(t *testing.T) {
	var events []Event
	turn := &claudeTurn{emit: func(e Event) { events = append(events, e) }}
	for _, line := range []string{
		`{"type":"stream_event","event":{"type":"message_start"}}`,
		`{"type":"stream_event","event":{"type":"content_block_start","content_block":{"type":"thinking","thinking":""}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"Reuse the "}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"signature_delta","signature":"x"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"sidebar."}}}`,
		`{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"Reuse the sidebar."}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"Not streamed."},{"type":"tool_use","id":"t1","name":"mcp__blueline__read_skill","input":{"path":"skills/execute.md"}}]}}`,
	} {
		turn.handle([]byte(line))
	}
	want := []string{"thought new ", "thought Reuse the ", "thought sidebar.", "thought new Not streamed.", "call t1 mcp__blueline__read_skill running Read skill [execute.md]"}
	if got := describeEvents(events); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("events:\n%s", strings.Join(got, "\n"))
	}
}

func TestClaudeTurnAttributesSubagentCalls(t *testing.T) {
	var events []Event
	turn := &claudeTurn{emit: func(e Event) { events = append(events, e) }}
	for _, line := range []string{
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"task1","name":"Task","input":{"description":"Permissions screen","prompt":"Build it."}}]}}`,
		`{"type":"stream_event","parent_tool_use_id":"task1","event":{"type":"content_block_start","content_block":{"type":"tool_use","id":"c1","name":"mcp__blueline__execute"}}}`,
		`{"type":"stream_event","parent_tool_use_id":"task1","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"hidden"}}}`,
		`{"type":"assistant","parent_tool_use_id":"task1","message":{"content":[{"type":"text","text":"hidden"},{"type":"tool_use","id":"c1","name":"mcp__blueline__execute","input":{"description":"Add card"}}]}}`,
	} {
		turn.handle([]byte(line))
	}
	if len(events) != 3 {
		t.Fatalf("events: %+v", events)
	}
	task := events[0].Call
	if !task.Subagent || task.Parent != "" || task.Label() != "Permissions screen" || task.Prompt != "Build it." {
		t.Fatalf("sub-agent call: %+v", task)
	}
	for _, e := range events[1:] {
		if e.Call == nil || e.Call.ID != "c1" || e.Call.Parent != "task1" || e.Call.Subagent {
			t.Fatalf("call inside the sub-agent: %+v", e)
		}
	}
	if turn.last != "" {
		t.Fatalf("a sub-agent's text became the turn's reply: %q", turn.last)
	}
}

func TestClaudeProviderIsOfferedInPlaceOfItsAdapters(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", bin)
	for _, name := range []string{"claude", "claude-agent-acp", "codex-acp"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	providers, err := DetectProviders()
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(providers))
	for _, p := range providers {
		names = append(names, p.Name)
	}
	if !slices.Equal(names, []string{claudeProviderName, "Codex ACP"}) {
		t.Fatalf("providers = %v", names)
	}
	for old, want := range map[string]string{"Claude Agent ACP": claudeProviderName, "Codex ACP": "Codex ACP", "": "", claudeProviderName: claudeProviderName} {
		if got := CurrentProviderName(old, providers); got != want {
			t.Errorf("CurrentProviderName(%q) = %q, want %q", old, got, want)
		}
	}
	// Without the CLI, the adapter stays selectable under its own name.
	if got := CurrentProviderName("Claude Agent ACP", providers[1:]); got != "Claude Agent ACP" {
		t.Errorf("name changed without a native provider: %q", got)
	}
}

func TestClaudeOptions(t *testing.T) {
	opts, err := Provider{claude: true}.Options(context.Background(), "")
	if err != nil || !hasModel(opts, opts.DefaultModel) || len(opts.EffortsFor(opts.DefaultModel).Choices) == 0 || len(opts.EffortsFor("haiku").Choices) != 0 {
		t.Fatalf("options = %+v, %v", opts, err)
	}
}

func hasModel(o Options, id string) bool {
	return slices.ContainsFunc(o.Models, func(c Choice) bool { return c.ID == id })
}

// TestClaudeHelperProcess plays the claude CLI for the tests above.
// An interrupt leaves background tasks running, so a turn that has any ends
// the process rather than wait for them.
func TestClaudeCancelEndsAProcessWithBackgroundTasks(t *testing.T) {
	provider, log := fakeClaude(t, "slow")
	key := t.Name()
	req := claudeTestRequest(t, key, "slow background")
	var saved []string
	req.OnSession = func(id string) { saved = append(saved, id) }
	ctx, cancel := context.WithCancel(context.Background())
	req.OnEvent = func(Event) { cancel() }
	if _, err := provider.Run(ctx, req); err == nil {
		t.Fatal("cancelled turn succeeded")
	}
	sessions.Lock()
	_, kept := sessions.kept[key]
	sessions.Unlock()
	if kept || len(saved) != 0 {
		t.Fatalf("the process outlived a stop with background tasks: kept=%v saved=%v", kept, saved)
	}
	req.OnEvent, req.Prompt, req.SessionID = nil, "quick", "33333333-3333-4333-8333-333333333333"
	next, cancelNext := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelNext()
	if _, err := provider.Run(next, req); err != nil {
		t.Fatal(err)
	}
	if launches := claudeLaunches(t, log); len(launches) != 2 {
		t.Fatalf("launches = %d, want a new process for the next turn", len(launches))
	}
}

func TestClaudeHelperProcess(_ *testing.T) {
	mode := os.Getenv("BLUELINE_TEST_CLAUDE")
	if mode == "" {
		return
	}
	i := slices.Index(os.Args, "--")
	argv := os.Args[i+1:]
	if f, err := os.OpenFile(os.Getenv("BLUELINE_TEST_CLAUDE_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil { //nolint:gosec // G703: opens the log path the test env names
		line, _ := json.Marshal(argv)
		fmt.Fprintf(f, "%s\n", line)
		_ = f.Close()
	}
	id, resumed := flagValue(argv, "--resume")
	if !resumed {
		id, _ = flagValue(argv, "--session-id")
	}
	if mode == "noresume" && resumed {
		fmt.Fprintln(os.Stderr, "No conversation found with session ID: "+id)
		os.Exit(1)
	}
	if mode == "crash" {
		fmt.Fprintln(os.Stderr, "authentication failed")
		os.Exit(1)
	}
	out := json.NewEncoder(os.Stdout)
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(nil, 64<<20)
	turns := 0
	for scanner.Scan() {
		var in struct {
			Type    string `json:"type"`
			Request struct {
				Subtype string `json:"subtype"`
			} `json:"request"`
			Message struct {
				Content []struct {
					Type   string `json:"type"`
					Text   string `json:"text"`
					Source struct {
						MediaType string `json:"media_type"`
						Data      string `json:"data"`
					} `json:"source"`
				} `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(scanner.Bytes(), &in) != nil || in.Type != "user" {
			continue
		}
		turns++
		text, images := "", 0
		for _, block := range in.Message.Content {
			switch {
			case block.Type == "text":
				text = block.Text
			case block.Type == "image" && block.Source.MediaType == "image/png" && block.Source.Data != "":
				images++
			}
		}
		_ = out.Encode(map[string]any{"type": "system", "subtype": "init", "session_id": id})
		if mode == "error" {
			_ = out.Encode(map[string]any{"type": "result", "subtype": "success", "is_error": true, "result": "Not logged in · Please run /login", "session_id": id})
			continue
		}
		if strings.Contains(text, "slow") && (mode == "slow" || mode == "stubborn") {
			if strings.Contains(text, "background") {
				_ = out.Encode(map[string]any{"type": "system", "subtype": "background_tasks_changed", "tasks": []any{map[string]any{"task_id": "t1", "task_type": "local_agent", "description": "Review"}}})
			}
			_ = out.Encode(map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "text", "text": "thinking"}}}})
			if mode == "stubborn" {
				select {}
			}
			for scanner.Scan() {
				if strings.Contains(scanner.Text(), `"subtype":"interrupt"`) {
					break
				}
			}
			_ = out.Encode(map[string]any{"type": "result", "subtype": "error_during_execution", "is_error": true, "session_id": id})
			continue
		}
		if mode == "control" {
			_ = out.Encode(map[string]any{"type": "control_request", "request_id": "req-1", "request": map[string]any{"subtype": "can_use_tool", "tool_name": "Read"}})
			answer := "none"
			for scanner.Scan() {
				var resp struct {
					Type     string `json:"type"`
					Response struct {
						Subtype   string `json:"subtype"`
						RequestID string `json:"request_id"`
						Error     string `json:"error"`
					} `json:"response"`
				}
				if json.Unmarshal(scanner.Bytes(), &resp) == nil && resp.Type == "control_response" {
					answer = resp.Response.Subtype + ":" + resp.Response.RequestID + ":" + resp.Response.Error
					break
				}
			}
			text = answer
		}
		if text == "COMPACT_WINDOW" {
			text = os.Getenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW")
		}
		if text == "AUTO_MEMORY" {
			text = os.Getenv("CLAUDE_CODE_DISABLE_AUTO_MEMORY")
		}
		if strings.Contains(text, "TOOL") {
			stream := func(event map[string]any) { _ = out.Encode(map[string]any{"type": "stream_event", "event": event}) }
			stream(map[string]any{"type": "content_block_start", "content_block": map[string]any{"type": "text"}})
			stream(map[string]any{"type": "content_block_delta", "delta": map[string]any{"type": "text_delta", "text": "working"}})
			_ = out.Encode(map[string]any{"type": "assistant", "message": map[string]any{"content": []any{
				map[string]any{"type": "text", "text": "working"},
				map[string]any{"type": "tool_use", "id": "toolu_1", "name": "mcp__blueline__execute", "input": map[string]any{"description": "Make it blue"}},
			}}})
			_ = out.Encode(map[string]any{"type": "user", "message": map[string]any{"content": []any{
				map[string]any{"type": "tool_result", "tool_use_id": "toolu_1", "is_error": true, "content": []any{map[string]any{"type": "text", "text": "boom"}}},
			}}})
		}
		_ = out.Encode(map[string]any{"type": "result", "subtype": "success", "is_error": false, "result": fmt.Sprintf("turn %d: %s images=%d", turns, text, images), "session_id": id})
	}
	os.Exit(0)
}

// A thinking block with no text still reports a thought, once, whether or not
// it streamed.
func TestClaudeTurnReportsEmptyThinking(t *testing.T) {
	var events []Event
	turn := &claudeTurn{emit: func(e Event) { events = append(events, e) }}
	for _, line := range []string{
		`{"type":"stream_event","event":{"type":"message_start"}}`,
		`{"type":"stream_event","event":{"type":"content_block_start","content_block":{"type":"thinking","thinking":""}}}`,
		`{"type":"assistant","message":{"content":[{"type":"thinking","thinking":""}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"thinking","thinking":""}]}}`,
	} {
		turn.handle([]byte(line))
	}
	want := []string{"thought new ", "thought new "}
	if got := describeEvents(events); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("events:\n%s", strings.Join(got, "\n"))
	}
}

func claudeEvents(t *testing.T, turn *claudeTurn, lines ...string) []Event {
	t.Helper()
	var events []Event
	turn.emit = func(e Event) { events = append(events, e) }
	for _, line := range lines {
		turn.handle([]byte(line))
	}
	return events
}

func TestClaudeTurnReportsToolInputOutputAndDiff(t *testing.T) {
	events := claudeEvents(t, &claudeTurn{},
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"b1","name":"Bash","input":{"command":"ls"}},{"type":"tool_use","id":"e1","name":"Edit","input":{"file_path":"/a/b.go","old_string":"x\ny","new_string":"x\nz"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"b1","content":[{"type":"text","text":"a.go"},{"type":"text","text":"b.go"}]}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"b1","is_error":true,"content":"Exit code 2\nboom"}]}}`,
	)
	bash, edit, ok, failed := events[0].Call, events[1].Call, events[2].Call, events[3].Call
	if bash.Kind != KindCommand || !strings.Contains(bash.Input, `"command": "ls"`) || bash.Detail != "ls" {
		t.Fatalf("bash call: %+v", bash)
	}
	if edit.Kind != KindEdit || edit.Added != 1 || edit.Removed != 1 || !strings.Contains(edit.Diff, "-y\n+z") {
		t.Fatalf("edit call: %+v", edit)
	}
	if ok.Output != "a.go\nb.go" || ok.ExitCode != nil || ok.Status != ToolDone {
		t.Fatalf("successful result: %+v", ok)
	}
	if failed.Status != ToolFailed || failed.ExitCode == nil || *failed.ExitCode != 2 {
		t.Fatalf("failed result: %+v", failed)
	}
}

func TestClaudeWriteWritesAWholeFile(t *testing.T) {
	events := claudeEvents(t, &claudeTurn{},
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"w1","name":"Write","input":{"file_path":"/a/new.go","content":"package a\n"}},{"type":"tool_use","id":"e1","name":"Edit","input":{"file_path":"/a/b.go","old_string":"x","new_string":"y"}}]}}`,
	)
	if write, edit := events[0].Call, events[1].Call; !write.Writes || write.Removed != 0 || edit.Writes {
		t.Fatalf("write %+v, edit %+v", write, edit)
	}
}

func TestClaudeTurnReportsTodoWriteAsPlan(t *testing.T) {
	events := claudeEvents(t, &claudeTurn{},
		`{"type":"stream_event","event":{"type":"content_block_start","content_block":{"type":"tool_use","id":"w1","name":"TodoWrite"}}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"w1","name":"TodoWrite","input":{"todos":[{"content":"Build","status":"in_progress","activeForm":"Building"},{"content":"Test","status":"pending","activeForm":"Testing"}]}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"w1","content":"Todos modified"}]}}`,
	)
	if len(events) != 1 || events[0].Call != nil || len(events[0].Plan) != 2 ||
		events[0].Plan[0] != (PlanEntry{Content: "Build", Status: PlanActive}) {
		t.Fatalf("events: %+v", events)
	}
}

func TestClaudeTurnReportsNotices(t *testing.T) {
	events := claudeEvents(t, &claudeTurn{},
		`{"type":"system","subtype":"compact_boundary","compact_metadata":{"trigger":"auto","pre_tokens":150000}}`,
		`{"type":"system","subtype":"api_retry","attempt":2,"max_retries":10,"retry_delay_ms":7600,"error_status":429}`,
		`{"type":"system","subtype":"api_retry","attempt":1,"max_retries":3,"retry_delay_ms":500,"error_status":529}`,
	)
	if events[0].Notice.Kind != NoticeCompacted ||
		*events[1].Notice != (Notice{Kind: NoticeRetry, Text: "Rate limited, retry 2 of 10 in 8s"}) ||
		events[2].Notice.Text != "Overloaded, retry 1 of 3 in 1s" {
		t.Fatalf("events: %+v %+v %+v", events[0].Notice, events[1].Notice, events[2].Notice)
	}
}

func TestClaudeTurnReportsUsageAndCostDelta(t *testing.T) {
	turn := &claudeTurn{priorCost: 0.25}
	events := claudeEvents(t, turn,
		`{"type":"assistant","message":{"usage":{"input_tokens":10,"cache_creation_input_tokens":20,"cache_read_input_tokens":300,"output_tokens":5},"content":[]}}`,
		`{"type":"assistant","parent_tool_use_id":"task1","message":{"usage":{"input_tokens":999},"content":[]}}`,
		`{"type":"result","subtype":"success","result":"ok","total_cost_usd":0.75,"usage":{"input_tokens":10,"cache_creation_input_tokens":20,"cache_read_input_tokens":300,"output_tokens":50},"modelUsage":{"small":{"contextWindow":200000},"main":{"contextWindow":1000000}}}`,
	)
	if len(events) != 2 || events[0].Usage.ContextUsed != 330 {
		t.Fatalf("events: %+v", events)
	}
	if u := *events[1].Usage; u != (Usage{InputTokens: 330, OutputTokens: 50, ContextSize: 1000000, Cost: 0.5, Currency: "USD"}) {
		t.Fatalf("result usage: %+v", u)
	}
	if turn.totalCost != 0.75 {
		t.Fatalf("running total = %v", turn.totalCost)
	}
}

// A sub-agent sent to the background keeps running past the CLI's result for
// the request, and the turn goes on until the CLI's own follow-up turn ends.
func TestClaudeTurnWaitsForBackgroundTasks(t *testing.T) {
	turn := &claudeTurn{}
	var events []Event
	turn.emit = func(e Event) { events = append(events, e) }
	feed := func(line string) bool { return turn.handle([]byte(line)) }
	for _, line := range []string{
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"bg1","name":"Agent","input":{"description":"Review screens","prompt":"Compare them."}}]}}`,
		`{"type":"system","subtype":"task_started","task_id":"t1","tool_use_id":"bg1","description":"Review screens","task_type":"local_agent","is_backgrounded":true}`,
		`{"type":"system","subtype":"background_tasks_changed","tasks":[{"task_id":"t1","task_type":"local_agent","description":"Review screens"},{"task_id":"w1","task_type":"monitor","description":"watch","ambient":true}]}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"bg1","content":"Async agent launched successfully."}]}}`,
	} {
		feed(line)
	}
	if feed(`{"type":"result","subtype":"success","result":"Reviewers are running.","usage":{"output_tokens":5}}`) {
		t.Fatal("the turn ended while a background sub-agent was running")
	}
	for _, e := range events {
		if e.Call != nil && e.Call.ID == "bg1" && e.Call.Status == ToolDone {
			t.Fatalf("the launch result finished the background sub-agent: %+v", e.Call)
		}
	}
	feed(`{"type":"assistant","parent_tool_use_id":"bg1","message":{"content":[{"type":"tool_use","id":"c1","name":"mcp__blueline__get_screenshot","input":{}}]}}`)
	feed(`{"type":"system","subtype":"task_notification","task_id":"t1","tool_use_id":"bg1","status":"completed","summary":"All screens match.","output_file":"/tmp/t1"}`)
	feed(`{"type":"system","subtype":"background_tasks_changed","tasks":[{"task_id":"w1","task_type":"monitor","description":"watch","ambient":true}]}`)
	if !feed(`{"type":"result","subtype":"success","result":"Everything matches.","usage":{"output_tokens":7}}`) {
		t.Fatal("the turn did not end once its background work had")
	}
	if turn.reply != "Everything matches." {
		t.Fatalf("reply = %q", turn.reply)
	}
	var background, done, inside bool
	var output int64
	for _, e := range events {
		switch {
		case e.Call != nil && e.Call.ID == "bg1" && e.Call.Status == ToolRunning && e.Call.Background:
			background = true
		case e.Call != nil && e.Call.ID == "bg1" && e.Call.Status == ToolDone:
			done = e.Call.Output == "All screens match."
		case e.Call != nil && e.Call.ID == "c1":
			inside = e.Call.Parent == "bg1"
		case e.Usage != nil:
			output = e.Usage.OutputTokens
		}
	}
	if !background || !done || !inside {
		t.Fatalf("background=%v done=%v inside=%v: %+v", background, done, inside, events)
	}
	if output != 12 {
		t.Fatalf("output tokens = %d, want both results' total", output)
	}
}
