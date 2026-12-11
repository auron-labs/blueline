package cli

// A fake Codex for the headless agent tests. A script named codex on PATH
// re-runs this test binary, which reads the arguments Blueline gives Codex and
// reaches the tool host through the same MCP relay `blueline-cli mcp` uses.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// The environment `blueline-cli mcp` reads: the agent turn's token, which becomes the
// client ID, and the headless run's own tool socket.
const (
	agentTurnEnv  = "BLUELINE_AGENT_TURN"
	toolSocketEnv = "BLUELINE_TOOL_SOCKET"
)

const (
	fakeCodexEnv = "BLUELINE_FAKE_CODEX" // scenario to play
	fakeLogEnv   = "BLUELINE_FAKE_LOG"   // file that receives the invocation, as JSON
	fakeReadyEnv = "BLUELINE_FAKE_READY" // file the "wait" scenario creates once it has edited
)

func installFakeCodex(t *testing.T, scenario string) (logPath string) {
	t.Helper()
	bin := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nexec '" + self + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "codex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	logPath = filepath.Join(t.TempDir(), "invocation.json")
	t.Setenv("PATH", bin)
	t.Setenv("BLUELINE_CLI", self)
	t.Setenv(fakeCodexEnv, scenario)
	t.Setenv(fakeLogEnv, logPath)
	return logPath
}

type fakeInvocation struct {
	Args   []string `json:"args"`
	Prompt string   `json:"prompt"`
}

func readInvocation(t *testing.T, path string) fakeInvocation {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the agent was not run: %v", err)
	}
	var inv fakeInvocation
	if err := json.Unmarshal(raw, &inv); err != nil {
		t.Fatal(err)
	}
	return inv
}

func (inv fakeInvocation) after(flag string) string {
	for i, a := range inv.Args {
		if a == flag && i+1 < len(inv.Args) {
			return inv.Args[i+1]
		}
	}
	return ""
}

func runFakeCodex(scenario string, args []string) int {
	if len(args) > 0 && args[0] == "debug" {
		fmt.Println(`{"models":[{"slug":"fake-1","display_name":"Fake One","visibility":"list","default_reasoning_level":"medium","supported_reasoning_levels":[{"effort":"low"},{"effort":"medium"}]}]}`)
		return 0
	}
	prompt, _ := io.ReadAll(os.Stdin)
	raw, _ := json.Marshal(fakeInvocation{Args: args, Prompt: string(prompt)})
	_ = os.WriteFile(os.Getenv(fakeLogEnv), raw, 0o644) //nolint:gosec // G703: the test sets this path in its temp dir
	if scenario == "fail" {
		fmt.Fprintln(os.Stderr, "the model is unavailable")
		return 3
	}

	var out string
	env := map[string]string{}
	for i, a := range args {
		switch {
		case a == "--output-last-message":
			out = args[i+1]
		case strings.HasPrefix(a, "mcp_servers.blueline.env="):
			for _, m := range regexp.MustCompile(`"([A-Z_]+)"="([^"]*)"`).FindAllStringSubmatch(a, -1) {
				env[m[1]] = m[2]
			}
		}
	}
	if err := os.Setenv(agentTurnEnv, env[agentTurnEnv]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	sock := env[toolSocketEnv]
	design := regexp.MustCompile(`Current design: (\S+)`).FindStringSubmatch(string(prompt))[1]

	n := 0
	call := func(tool, description string, args any) (string, error) {
		n++
		id := fmt.Sprintf("c%d", n)
		input, _ := json.Marshal(args)
		arguments := map[string]any{"description": description}
		_ = json.Unmarshal(input, &arguments)
		event := func(kind, status string) {
			line, _ := json.Marshal(map[string]any{"type": "item." + kind, "item": map[string]any{
				"id": id, "type": "mcp_tool_call", "server": "blueline", "tool": tool, "arguments": arguments, "status": status,
			}})
			fmt.Println(string(line))
		}
		event("started", "in_progress")
		text, err := callToolBus(sock, tool, input)
		status := "completed"
		if err != nil {
			status = "failed"
		}
		event("completed", status)
		return text, err
	}
	say := func(text string) {
		line, _ := json.Marshal(map[string]any{"type": "item.completed", "item": map[string]any{"id": "m", "type": "agent_message", "text": text}})
		fmt.Println(string(line))
	}

	say("Starting.")
	if scenario != "eval-seed" {
		if _, err := call("execute", "Add a login frame", map[string]any{"filePath": design, "input": `doc.create("frame", {name: "Login", x: 0, y: 0, width: 360, height: 640})`}); err != nil {
			say("execute failed: " + err.Error())
			return 1
		}
	}
	summary := "Done."
	switch scenario {
	case "design":
		text, err := call("create_design", "Add a second screen", map[string]any{"name": "Second"})
		if err != nil {
			say("create_design failed: " + err.Error())
			return 1
		}
		var created struct {
			FilePath string `json:"filePath"`
		}
		_ = json.Unmarshal([]byte(text), &created)
		if _, err := call("execute", "Fill the second screen", map[string]any{"filePath": created.FilePath, "input": `doc.create("frame", {name: "Second", x: 0, y: 0, width: 100, height: 100})`}); err != nil {
			say("execute failed: " + err.Error())
			return 1
		}
	case "eval":
		_, err := call("read_skill", "Read craft", map[string]any{"path": "craft.md"})
		if err == nil {
			_, err = call("execute", "Fill the screen", map[string]any{"filePath": design, "input": `
				const login = doc.children()[0];
				doc.set(login, "fill", "#f7f1e8");
				doc.create("text", {content: "Welcome", fontFamily: "serif", fontSize: 32, fill: "#2b2118"}, login);
				doc.create("frame", {width: 200, height: 48, fill: "#c0532d", cornerRadius: 8, stroke: "#2b2118", strokeWidth: 1}, login);
				doc.create("text", {content: "Sign in", fontFamily: "monospace", fontSize: 16, fill: "#c0532d"}, login);`})
		}
		if err != nil {
			say("eval failed: " + err.Error())
			return 1
		}
	case "eval-seed":
		text, err := call("get_style", "Read the attached system", map[string]any{"name": "document", "filePath": design})
		if err != nil || !strings.Contains(text, "romlin:game-card") {
			say("missing seeded design system: " + text)
			return 1
		}
		_, err = call("execute", "Edit the seeded screen", map[string]any{"filePath": design, "input": `
			if (doc.get("screen-title", "content") !== "Your games, ready to play") throw new Error("missing original screen");
			doc.set("screen-title", "content", "Purchased games");`})
		if err != nil {
			say("seeded eval failed: " + err.Error())
			return 1
		}
	case "libraries":
		if err := playLibraries(call, design); err != nil {
			say("libraries failed: " + err.Error())
			return 1
		}
	case "delete":
		_, err := call("delete_design", "Remove the design", map[string]any{"filePath": design})
		if err == nil {
			summary = "Deleted."
		} else {
			summary = "Not deleted: " + err.Error()
		}
	case "wait":
		_ = os.WriteFile(os.Getenv(fakeReadyEnv), nil, 0o644) //nolint:gosec // G703: the test sets this path in its temp dir
		time.Sleep(time.Minute)
	}
	say(summary)
	if scenario == "eval" {
		fmt.Println(`{"type":"turn.completed","usage":{"input_tokens":1200,"output_tokens":300}}`)
	}
	_ = os.WriteFile(out, []byte(summary), 0o644) //nolint:gosec // G703: Blueline chose this path, as it does for Codex
	return 0
}

// callToolBus sends one tool_request frame to the tool socket, as `blueline-cli mcp`
// does for the turn's token, and returns the result as text.
func callToolBus(sock, tool string, payload []byte) (string, error) {
	var dialer net.Dialer
	conn, err := dialer.DialContext(context.Background(), "unix", sock)
	if err != nil {
		return "", fmt.Errorf("dial tool socket: %w", err)
	}
	defer func() { _ = conn.Close() }()
	frame, _ := json.Marshal(map[string]any{"type": "tool_request", "data": map[string]any{
		"client_id": os.Getenv(agentTurnEnv), "request_id": 1, "name": tool, "payload": json.RawMessage(payload),
	}})
	if _, err := conn.Write(append(frame, '\n')); err != nil {
		return "", fmt.Errorf("send tool request: %w", err)
	}
	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 64<<10), 64<<20)
	if !sc.Scan() {
		return "", errors.New("the tool socket closed without replying")
	}
	var resp struct {
		Data struct {
			Result json.RawMessage `json:"result"`
			Error  string          `json:"error"`
		} `json:"data"`
	}
	if err := json.Unmarshal(sc.Bytes(), &resp); err != nil {
		return "", fmt.Errorf("decode tool reply: %w", err)
	}
	if resp.Data.Error != "" {
		return "", errors.New(resp.Data.Error)
	}
	var text string
	if json.Unmarshal(resp.Data.Result, &text) == nil {
		return text, nil
	}
	return string(resp.Data.Result), nil
}

// playLibraries is an agent adding the Kit library to the project, using it in
// the design, binding it to the project's only design system from the matches
// auto-match proposed, and placing its Button.
func playLibraries(call func(tool, description string, args any) (string, error), design string) error {
	do := func(tool, description string, args any) (map[string]any, error) {
		text, err := call(tool, description, args)
		var out map[string]any
		if err == nil {
			_ = json.Unmarshal([]byte(text), &out)
		}
		return out, err
	}
	listed, err := do("list_libraries", "Find libraries", map[string]any{})
	if err != nil {
		return err
	}
	kit := listed["global"].([]any)[0].(map[string]any)
	if _, err := do("add_library_to_project", "Add Kit", map[string]any{"libraryId": kit["id"]}); err != nil {
		return err
	}
	used, err := do("use_library", "Use Kit", map[string]any{"filePath": design, "library": "Kit"})
	if err != nil {
		return err
	}
	proposed, err := do("bind_library_tokens", "Match tokens", map[string]any{"library": "Kit", "autoMatch": true})
	if err != nil {
		return err
	}
	if _, err := do("bind_library_tokens", "Bind tokens", map[string]any{"library": "Kit", "bindings": proposed["suggestedBindings"]}); err != nil {
		return err
	}
	place := fmt.Sprintf(`doc.create("ref", {ref: "%s:button", x: 10, y: 10})`, used["alias"])
	_, err = do("execute", "Place a Button", map[string]any{"filePath": design, "input": place})
	return err
}
