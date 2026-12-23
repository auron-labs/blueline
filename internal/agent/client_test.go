package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func fakeAgentCLI(t *testing.T, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell process fixture requires Unix")
	}
	path := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nset -eu\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAgentCommandAndResponse(t *testing.T) {
	dir := t.TempDir()
	// The fixture checks the working directory and the per-invocation MCP configuration.
	executable := fakeAgentCLI(t, `test "$1" = exec
shift
model= sandbox= output= cd= ignored= rules= ephemeral= command= args= env= approval= timeout= effort= json=
while [ "$#" -gt 0 ]; do
 case "$1" in
 --model) shift; model=$1;;
 --sandbox) shift; sandbox=$1;;
 --output-last-message) shift; output=$1;;
 --cd) shift; cd=$1;;
 -c) shift; case "$1" in
   mcp_servers.blueline.command=*) command=${1#*=};;
   mcp_servers.blueline.args=*) args=${1#*=};;
   mcp_servers.blueline.env=*) env=${1#*=};;
   mcp_servers.blueline.default_tools_approval_mode=*) approval=${1#*=};;
   mcp_servers.blueline.tool_timeout_sec=*) timeout=${1#*=};;
   model_reasoning_effort=*) effort=${1#*=};;
  esac;;
 --json) json=yes;;
 --ignore-user-config) ignored=yes;;
 --ignore-rules) rules=yes;;
 --ephemeral) ephemeral=yes;;
 esac
 shift
done
test "$model" = gpt-6-astra
test "$effort" = '"high"'
test "$json" = yes
test "$sandbox" = read-only
test "$cd" = "`+dir+`"
test "$PWD" = "`+dir+`"
test "$ignored$rules$ephemeral" = yesyesyes
test "$command" = '"/opt/pen poc"'
test "$args" = '["mcp"]'
test "$env" = '{"BLUELINE_AGENT_TURN"="turn-1"}'
test "$approval" = '"approve"'
test "$timeout" = 3600
prompt=$(cat)
test "$prompt" = 'A real request'
echo ' Added two designs ' > "$output"
echo '{"type":"thread.started","thread_id":"t"}'
echo '{"type":"item.started","item":{"id":"r0","type":"reasoning","text":""}}'
echo '{"type":"item.completed","item":{"id":"r0","type":"reasoning","text":"**Checking the project**"}}'
echo '{"type":"item.completed","item":{"id":"i0","type":"agent_message","text":"Looking at the project."}}'
echo '{"type":"item.started","item":{"id":"i1","type":"mcp_tool_call","server":"blueline","tool":"execute","arguments":{"description":"Add a sign-in card","input":"x"},"result":null,"error":null,"status":"in_progress"}}'
echo '{"type":"item.completed","item":{"id":"i1","type":"mcp_tool_call","server":"blueline","tool":"execute","arguments":{"description":"Add a sign-in card","input":"x"},"result":{"content":[{"type":"text","text":"ok"}]},"error":null,"status":"completed"}}'
echo '{"type":"item.started","item":{"id":"i2","type":"mcp_tool_call","server":"blueline","tool":"get_app_state","arguments":{},"result":null,"error":null,"status":"in_progress"}}'
echo '{"type":"item.completed","item":{"id":"i2","type":"mcp_tool_call","server":"blueline","tool":"get_app_state","arguments":{},"result":{"content":[{"type":"text","text":"Blueline is not running."}]},"error":null,"status":"failed"}}'
echo '{"type":"item.started","item":{"id":"i3","type":"mcp_tool_call","server":"blueline","tool":"save","arguments":{"filePath":"a.ble"},"result":null,"error":null,"status":"in_progress"}}'
echo '{"type":"item.completed","item":{"id":"i3","type":"mcp_tool_call","server":"blueline","tool":"save","arguments":{"filePath":"a.ble"},"result":null,"error":{"message":"read-only file system"},"status":"failed"}}'
echo 'not json'
echo '{"type":"item.completed","item":{"id":"i4","type":"command_execution","command":"ls","status":"completed"}}'
echo '{"type":"item.completed","item":{"id":"i5","type":"agent_message","text":"Added two designs"}}'
`)
	ctx := t.Context()
	var events []Event
	req := Request{Prompt: "A real request", Dir: dir, Model: "gpt-6-astra", Effort: "high", OnEvent: func(e Event) { events = append(events, e) }, Tools: ToolServer{Command: "/opt/pen poc", Args: []string{"mcp"}, Env: map[string]string{"BLUELINE_AGENT_TURN": "turn-1"}}}
	got, err := (Provider{executable: executable, codex: true}).Run(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if got != "Added two designs" {
		t.Fatalf("summary=%q", got)
	}
	if ctx.Err() != nil {
		t.Fatalf("successful run canceled request: %v", ctx.Err())
	}
	want := []string{
		"thought new **Checking the project**",
		"message new Looking at the project.",
		"call i1 execute running Add a sign-in card",
		"call i1 execute done Add a sign-in card",
		"call i2 get_app_state running Get app state",
		"call i2 get_app_state failed Get app state: Blueline is not running.",
		"call i3 save running Save [a.ble]",
		"call i3 save failed Save [a.ble]: read-only file system",
		"call i4 command_execution done Command execution [ls]",
		"message new Added two designs",
	}
	if got := describeEvents(events); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("events:\n%s", strings.Join(got, "\n"))
	}
}

func describeEvents(events []Event) []string {
	var lines []string
	for _, e := range events {
		switch {
		case e.Call != nil:
			line := "call " + e.Call.ID + " " + e.Call.Name + " " + string(e.Call.Status) + " " + e.Call.Label()
			if e.Call.Detail != "" {
				line += " [" + e.Call.Detail + "]"
			}
			if e.Call.Error != "" {
				line += ": " + e.Call.Error
			}
			lines = append(lines, line)
		case e.Thought && e.NewMessage:
			lines = append(lines, "thought new "+e.Text)
		case e.Thought:
			lines = append(lines, "thought "+e.Text)
		case e.NewMessage:
			lines = append(lines, "message new "+e.Text)
		default:
			lines = append(lines, "message "+e.Text)
		}
	}
	return lines
}

func TestCodexFallbackModelAndFailureDetails(t *testing.T) {
	executable := fakeAgentCLI(t, `while [ "$#" -gt 0 ]; do
 case "$1" in
 --model) shift; test "$1" = gpt-6.1-sol;;
 -c) shift; case "$1" in model_reasoning_effort=*) exit 3;; esac;;
 esac
 shift
done
echo '{"type":"error","message":"model unavailable"}'
exit 1
`)
	_, err := runAgent(context.Background(), executable, Request{Prompt: "request", Dir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "model unavailable") {
		t.Fatalf("error=%v", err)
	}
}

func TestAgentCommandFailuresAndCancel(t *testing.T) {
	t.Run("provider error", func(t *testing.T) {
		_, err := runAgent(context.Background(), fakeAgentCLI(t, "echo 'Sign in with codex login' >&2\nexit 1\n"), Request{Prompt: "request", Dir: t.TempDir()})
		if err == nil || !strings.Contains(err.Error(), "codex login") {
			t.Fatalf("error=%v", err)
		}
	})
	t.Run("cancel process tree", func(t *testing.T) {
		executable := fakeAgentCLI(t, "sleep 60 &\nwait\n")
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { _, err := runAgent(ctx, executable, Request{Prompt: "request", Dir: t.TempDir()}); done <- err }()
		time.AfterFunc(50*time.Millisecond, cancel)
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("error=%v", err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("cancel left process running")
		}
	})
	t.Run("bad image", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "reference.png")
		_ = os.WriteFile(path, []byte("not an image"), 0o600)
		_, err := runAgent(context.Background(), fakeAgentCLI(t, "exit 0\n"), Request{Prompt: "request", Dir: t.TempDir(), Images: []string{path}})
		if err == nil || !strings.Contains(err.Error(), "PNG or JPEG") {
			t.Fatalf("error=%v", err)
		}
	})
}

func TestCodexOptionsFromCatalog(t *testing.T) {
	executable := fakeAgentCLI(t, `test "$1 $2" = "debug models"
cat <<'JSON'
{"models":[
 {"slug":"big","display_name":"Big","visibility":"list","default_reasoning_level":"low","supported_reasoning_levels":[{"effort":"low"},{"effort":"xhigh"},{"effort":"ultra"}]},
 {"slug":"hidden","display_name":"Hidden","visibility":"hide","default_reasoning_level":"low","supported_reasoning_levels":[{"effort":"low"}]},
 {"slug":"small","visibility":"list","default_reasoning_level":"medium","supported_reasoning_levels":[{"effort":"medium"}]}
]}
JSON
`)
	opts, err := (Provider{executable: executable, codex: true}).Options(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if opts.DefaultModel != "big" || len(opts.Models) != 2 || opts.Models[1] != (Choice{ID: "small", Name: "small"}) {
		t.Fatalf("models=%+v default=%q", opts.Models, opts.DefaultModel)
	}
	if e := opts.EffortsFor(""); len(e.Choices) != 3 || e.Choices[1] != (Choice{ID: "xhigh", Name: "Extra high"}) || e.Default != "low" {
		t.Fatalf("efforts=%+v", e)
	}
	if e := opts.EffortsFor("small"); len(e.Choices) != 1 || e.Default != "medium" {
		t.Fatalf("small efforts=%+v", e)
	}
}

func TestCodexConversationResumesItsThread(t *testing.T) {
	// The fixture answers with the arguments and prompt it was given.
	executable := fakeAgentCLI(t, `out= prev=
for a in "$@"; do
 if [ "$prev" = --output-last-message ]; then out=$a; fi
 prev=$a
done
case " $* " in
 *" resume thread-1 - "*) mode=resumed;;
 *" --ephemeral "*) mode=ephemeral;;
 *) mode=kept;;
esac
echo '{"type":"thread.started","thread_id":"thread-1"}'
echo "$mode: $(cat)" > "$out"
`)
	run := func(req Request) (string, string) {
		var thread string
		req.OnSession = func(id string) { thread = id }
		got, err := runAgent(context.Background(), executable, req)
		if err != nil {
			t.Fatal(err)
		}
		return got, thread
	}
	base := Request{Instructions: "RULES", History: "HISTORY ", Prompt: "request", Dir: t.TempDir()}
	if got, thread := run(base); got != "ephemeral: RULES\n\nHISTORY request" || thread != "" {
		t.Fatalf("one-shot run = %q, thread %q", got, thread)
	}
	base.Conversation = "c"
	if got, thread := run(base); got != "kept: RULES\n\nHISTORY request" || thread != "thread-1" {
		t.Fatalf("first turn = %q, thread %q", got, thread)
	}
	base.SessionID = "thread-1"
	if got, thread := run(base); got != "resumed: request" || thread != "" {
		t.Fatalf("later turn = %q, thread %q", got, thread)
	}
}

func TestCodexFileChangeThatOnlyAddsWritesWholeFiles(t *testing.T) {
	var events []Event
	stream := `{"type":"item.completed","item":{"id":"f1","type":"file_change","changes":[{"path":"/p/a.go","kind":"add"},{"path":"/p/b.go","kind":"add"}],"status":"completed"}}`
	if _, _, err := readCodexEvents(strings.NewReader(stream), func(e Event) { events = append(events, e) }); err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || !events[0].Call.Writes {
		t.Fatalf("events: %+v", events)
	}
}

func TestReadCodexEventsRichItems(t *testing.T) {
	stream := strings.Join([]string{
		`{"type":"thread.started","thread_id":"t"}`,
		`{"type":"item.started","item":{"id":"c1","type":"command_execution","command":"go test ./...\nextra","aggregated_output":"","exit_code":null,"status":"in_progress"}}`,
		`{"type":"item.completed","item":{"id":"c1","type":"command_execution","command":"go test ./...\nextra","aggregated_output":"FAIL\n","exit_code":1,"status":"failed"}}`,
		`{"type":"item.completed","item":{"id":"c2","type":"command_execution","command":"rm x","aggregated_output":"","exit_code":null,"status":"declined"}}`,
		`{"type":"item.completed","item":{"id":"f1","type":"file_change","changes":[{"path":"/p/src/a.go","kind":"update"},{"path":"/p/b.go","kind":"add"}],"status":"completed"}}`,
		`{"type":"item.started","item":{"id":"w1","type":"web_search","query":"go embed"}}`,
		`{"type":"item.updated","item":{"id":"td","type":"todo_list","items":[{"text":"a","completed":true},{"text":"b","completed":false},{"text":"c","completed":false}]}}`,
		`{"type":"item.completed","item":{"id":"s1","type":"collab_tool_call","tool":"spawn_agent","prompt":"Audit the tokens\nmore detail","status":"completed"}}`,
		`{"type":"item.completed","item":{"id":"s2","type":"collab_tool_call","tool":"wait","status":"completed"}}`,
		`{"type":"item.completed","item":{"id":"e1","type":"error","message":"config deprecated"}}`,
		`{"type":"item.started","item":{"id":"m1","type":"mcp_tool_call","server":"docs","tool":"search","arguments":{"q":"x"},"status":"in_progress"}}`,
		`{"type":"item.completed","item":{"id":"w1","type":"web_search","query":"go embed"}}`,
		`{"type":"turn.completed","usage":{"input_tokens":100,"cached_input_tokens":60,"output_tokens":7}}`,
	}, "\n")
	var events []Event
	if _, _, err := readCodexEvents(strings.NewReader(stream), func(e Event) { events = append(events, e) }); err != nil {
		t.Fatal(err)
	}
	if len(events) != 11 {
		t.Fatalf("got %d events: %+v", len(events), events)
	}
	if c := events[0].Call; c.Status != ToolRunning || c.Kind != KindCommand || c.Detail != "go test ./..." {
		t.Errorf("started command: %+v", c)
	}
	if c := events[1].Call; c.Status != ToolFailed || c.Output != "FAIL" || c.ExitCode == nil || *c.ExitCode != 1 {
		t.Errorf("failed command: %+v", c)
	}
	if c := events[2].Call; c.Status != ToolFailed || c.ExitCode != nil {
		t.Errorf("declined command: %+v", c)
	}
	if c := events[3].Call; c.Kind != KindEdit || c.Detail != "a.go" || c.Diff != "" || c.Output != "update /p/src/a.go\nadd /p/b.go" || c.Writes {
		t.Errorf("file change: %+v", c)
	}
	if c := events[4].Call; c.Kind != KindWeb || c.Detail != "go embed" || c.Status != ToolRunning {
		t.Errorf("web search: %+v", c)
	}
	wantPlan := []PlanEntry{{"a", PlanDone}, {"b", PlanActive}, {"c", PlanPending}}
	if fmt.Sprint(events[5].Plan) != fmt.Sprint(wantPlan) {
		t.Errorf("plan: %+v", events[5].Plan)
	}
	if c := events[6].Call; !c.Subagent || c.Description != "Audit the tokens" || c.Prompt != "Audit the tokens\nmore detail" || c.Status != ToolDone {
		t.Errorf("sub-agent: %+v", c)
	}
	if n := events[7].Notice; n == nil || n.Kind != NoticeWarning || n.Text != "config deprecated" {
		t.Errorf("notice: %+v", events[7].Notice)
	}
	if c := events[8].Call; c.Kind != KindMCP || c.Server != "docs" || !strings.Contains(c.Input, `"q": "x"`) {
		t.Errorf("mcp call: %+v", c)
	}
	if c := events[9].Call; c.ID != "w1" || c.Status != ToolDone {
		t.Errorf("completed web search: %+v", c)
	}
	if u := events[10].Usage; u == nil || *u != (Usage{InputTokens: 100, OutputTokens: 7}) {
		t.Errorf("usage: %+v", u)
	}
}
