package agent

import (
	"context"
	"errors"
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
	if err := os.WriteFile(path, []byte("#!/bin/sh\nset -eu\n"+body), 0700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAgentCommandAndResponse(t *testing.T) {
	dir := t.TempDir()
	// The fixture checks the working directory and the per-invocation MCP configuration.
	executable := fakeAgentCLI(t, `test "$1" = exec
shift
model= sandbox= output= cd= ignored= rules= ephemeral= command= args= env= approval=
while [ "$#" -gt 0 ]; do
 case "$1" in
 --model) shift; model=$1;;
 --sandbox) shift; sandbox=$1;;
 --output-last-message) shift; output=$1;;
 --cd) shift; cd=$1;;
 -c) shift; case "$1" in
   mcp_servers.penpoc.command=*) command=${1#*=};;
   mcp_servers.penpoc.args=*) args=${1#*=};;
   mcp_servers.penpoc.env=*) env=${1#*=};;
   mcp_servers.penpoc.default_tools_approval_mode=*) approval=${1#*=};;
  esac;;
 --ignore-user-config) ignored=yes;;
 --ignore-rules) rules=yes;;
 --ephemeral) ephemeral=yes;;
 esac
 shift
done
test "$model" = gpt-6.1-sol
test "$sandbox" = read-only
test "$cd" = "`+dir+`"
test "$PWD" = "`+dir+`"
test "$ignored$rules$ephemeral" = yesyesyes
test "$command" = '"/opt/pen poc"'
test "$args" = '["mcp"]'
test "$env" = '{"PENPOC_AGENT_TURN"="turn-1"}'
test "$approval" = '"approve"'
prompt=$(cat)
test "$prompt" = 'A real request'
echo ' Added two designs ' > "$output"
`)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req := Request{Prompt: "A real request", Dir: dir, Tools: ToolServer{Command: "/opt/pen poc", Args: []string{"mcp"}, Env: map[string]string{"PENPOC_AGENT_TURN": "turn-1"}}}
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
		_ = os.WriteFile(path, []byte("not an image"), 0600)
		_, err := runAgent(context.Background(), fakeAgentCLI(t, "exit 0\n"), Request{Prompt: "request", Dir: t.TempDir(), Attachment: path})
		if err == nil || !strings.Contains(err.Error(), "PNG or JPEG") {
			t.Fatalf("error=%v", err)
		}
	})
}
