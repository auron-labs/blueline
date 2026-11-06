package agent

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	acp "github.com/caelis-labs/acp-go-sdk"
)

func fakeACPAgent(t *testing.T, mode string) Provider {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PENPOC_TEST_ACP", mode)
	return Provider{Name: "Test ACP", executable: executable, args: []string{"-test.run=^TestACPHelperProcess$"}}
}

// testRequest runs in a real directory and names a tool server, so the fixtures can check both on the wire.
func testRequest(t *testing.T, prompt string) Request {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return Request{Prompt: prompt, Dir: dir, Tools: ToolServer{Command: "/opt/penpoc", Args: []string{"mcp"}, Env: map[string]string{"PENPOC_AGENT_TURN": "turn-1"}}}
}

func TestAgentACP(t *testing.T) {
	for _, tc := range []struct{ mode, wantError string }{
		{"success", ""},
		{"permission", ""},
		{"auth", "sign in with this agent's CLI"},
		{"protocol", "unsupported ACP protocol version"},
		{"max_tokens", "max_tokens"},
		{"exit", "agent startup failed"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			provider := fakeACPAgent(t, tc.mode)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			summary, err := provider.Run(ctx, testRequest(t, "A real request"))
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Fatalf("error=%v, want %q", err, tc.wantError)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if summary != "Added two designs" {
				t.Fatalf("summary=%q", summary)
			}
		})
	}
}

func TestAgentACPActivityAndSelection(t *testing.T) {
	provider := fakeACPAgent(t, "config")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req := testRequest(t, "A real request")
	req.Model, req.Effort = "fast", "high"
	var events []Event
	req.OnEvent = func(e Event) { events = append(events, e) }
	if _, err := provider.Run(ctx, req); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"call c1 mcp__penpoc__execute running Add a card",
		"call c1  done Tool call",
		"call c2 mcp__penpoc__save running Save",
		"call c2  failed Tool call: disk full",
		"message new Added two ",
		"message designs",
	}
	if got := describeEvents(events); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("events:\n%s", strings.Join(got, "\n"))
	}
}

func TestACPOptions(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	opts, err := fakeACPAgent(t, "options").Options(ctx, testRequest(t, "").Dir)
	if err != nil {
		t.Fatal(err)
	}
	efforts := opts.EffortsFor("")
	if opts.DefaultModel != "default" || len(opts.Models) != 2 || opts.Models[1] != (Choice{"fast", "Fast"}) ||
		len(efforts.Choices) != 2 || efforts.Choices[1] != (Choice{"high", "High"}) || efforts.Default != "medium" {
		t.Fatalf("options=%+v", opts)
	}
	if none := acpConfigOptions(nil); len(none.Models) != 0 || none.DefaultModel != "" {
		t.Fatalf("agent without selectors listed options: %+v", none)
	}
}

func TestAgentACPImage(t *testing.T) {
	for _, mode := range []string{"image", "no-image"} {
		t.Run(mode, func(t *testing.T) {
			provider := fakeACPAgent(t, mode)
			path := filepath.Join(t.TempDir(), "reference.png")
			// A valid 1x1 PNG; the fixture checks bytes and MIME on the wire.
			data, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+aZ1kAAAAASUVORK5CYII=")
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			req := testRequest(t, "A real request")
			req.Attachment = path
			_, err := runACPAgent(ctx, provider, req)
			if mode == "image" && err != nil {
				t.Fatal(err)
			}
			if mode == "no-image" && (err == nil || !strings.Contains(err.Error(), "does not support reference images")) {
				t.Fatalf("error=%v", err)
			}
		})
	}
}

func TestAgentACPCancel(t *testing.T) {
	for _, mode := range []string{"cancel", "ignore-cancel"} {
		t.Run(mode, func(t *testing.T) {
			provider := fakeACPAgent(t, mode)
			marker := filepath.Join(t.TempDir(), "state")
			t.Setenv("PENPOC_TEST_ACP_MARKER", marker)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() { _, err := runACPAgent(ctx, provider, testRequest(t, "A real request")); done <- err }()
			deadline := time.NewTimer(5 * time.Second)
			defer deadline.Stop()
			ticker := time.NewTicker(10 * time.Millisecond)
			defer ticker.Stop()
			for {
				if _, err := os.Stat(marker); err == nil {
					break
				}
				select {
				case err := <-done:
					t.Fatalf("agent ended before prompt: %v", err)
				case <-deadline.C:
					t.Fatal("agent did not receive prompt")
				case <-ticker.C:
				}
			}
			cancel()
			select {
			case err := <-done:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("error=%v", err)
				}
			case <-time.After(4 * time.Second):
				t.Fatal("ACP cancellation did not stop the process")
			}
			if _, err := os.Stat(marker + ".cancelled"); err != nil {
				t.Fatalf("session/cancel was not delivered: %v", err)
			}
		})
	}
}

func TestAgentACPOutputLimit(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	client := &agentACPClient{session: "test", cancel: cancel}
	for _, text := range []string{strings.Repeat("x", summaryLimit), "x"} {
		_ = client.SessionUpdate(ctx, acp.SessionNotification{SessionId: "test", Update: acp.UpdateAgentMessageText(text)})
	}
	if context.Cause(ctx) == nil || !strings.Contains(context.Cause(ctx).Error(), "1 MiB") || client.text.Len() != summaryLimit {
		t.Fatalf("cause=%v, buffered=%d", context.Cause(ctx), client.text.Len())
	}
}

// This subprocess speaks JSON-RPC independently of the client SDK, checking the wire contract.
func TestACPHelperProcess(t *testing.T) {
	mode := os.Getenv("PENPOC_TEST_ACP")
	if mode == "" {
		return
	}
	if err := serveTestACP(mode); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	os.Exit(0)
}

func serveTestACP(mode string) error {
	if mode == "exit" {
		return errors.New("agent startup failed")
	}
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 4096), Limit*8)
	encoder := json.NewEncoder(os.Stdout)
	send := func(message any) error { return encoder.Encode(message) }
	respond := func(id json.RawMessage, result any) error {
		return send(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	}
	var promptID json.RawMessage
	readOnly := false
	configured := map[string]string{}
	finish := func() error {
		if mode == "config" {
			for _, update := range []map[string]any{
				{"sessionUpdate": "tool_call", "toolCallId": "c1", "title": "mcp__penpoc__execute", "status": "in_progress", "rawInput": map[string]any{"description": "Add a card"}},
				{"sessionUpdate": "tool_call_update", "toolCallId": "c1", "status": "completed"},
				{"sessionUpdate": "tool_call", "toolCallId": "c2", "title": "mcp__penpoc__save", "status": "in_progress"},
				{"sessionUpdate": "tool_call_update", "toolCallId": "c2", "status": "failed", "content": []map[string]any{{"type": "content", "content": map[string]any{"type": "text", "text": "disk full"}}}},
			} {
				if err := send(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": "test", "update": update}}); err != nil {
					return err
				}
			}
		}
		for _, chunk := range []struct{ session, kind, text string }{
			{"other", "agent_message_chunk", "ignore unrelated session"},
			{"test", "agent_thought_chunk", "ignore reasoning"},
			{"test", "agent_message_chunk", "Added two "},
			{"test", "agent_message_chunk", "designs"},
		} {
			if err := send(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{
				"sessionId": chunk.session, "update": map[string]any{"sessionUpdate": chunk.kind, "messageId": "m1", "content": map[string]any{"type": "text", "text": chunk.text}},
			}}); err != nil {
				return err
			}
		}
		stop := "end_turn"
		if mode == "max_tokens" {
			stop = "max_tokens"
		}
		return respond(promptID, map[string]any{"stopReason": stop})
	}
	askPermission := func(id, name string) error {
		return send(map[string]any{"jsonrpc": "2.0", "id": id, "method": "session/request_permission", "params": map[string]any{
			"sessionId": "test", "toolCall": map[string]any{"toolCallId": id, "title": name},
			"options": []map[string]string{{"optionId": "allow", "name": "Allow", "kind": "allow_once"}},
		}})
	}
	for scanner.Scan() {
		var request struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			Result json.RawMessage `json:"result"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &request); err != nil {
			return err
		}
		switch request.Method {
		case "initialize":
			var params acp.InitializeRequest
			if err := json.Unmarshal(request.Params, &params); err != nil {
				return err
			}
			if params.ClientCapabilities.Fs.ReadTextFile || params.ClientCapabilities.Fs.WriteTextFile || params.ClientCapabilities.Terminal {
				return errors.New("client advertised filesystem or terminal access")
			}
			version := 1
			if mode == "protocol" {
				version = 99
			}
			if err := respond(request.ID, map[string]any{"protocolVersion": version, "agentCapabilities": map[string]any{"promptCapabilities": map[string]bool{"image": mode == "image"}}}); err != nil {
				return err
			}
		case "session/new":
			var params acp.NewSessionRequest
			if err := json.Unmarshal(request.Params, &params); err != nil {
				return err
			}
			cwd, _ := os.Getwd()
			if params.Cwd != cwd {
				return fmt.Errorf("session cwd %q is not the agent's working directory %q", params.Cwd, cwd)
			}
			if mode == "options" {
				if len(params.McpServers) != 0 {
					return errors.New("options probe must not start tools")
				}
			} else {
				if len(params.McpServers) != 1 || params.McpServers[0].Stdio == nil {
					return errors.New("session/new did not carry the Penpoc MCP server")
				}
				server := params.McpServers[0].Stdio
				if server.Name != "penpoc" || server.Command != "/opt/penpoc" || strings.Join(server.Args, " ") != "mcp" ||
					len(server.Env) != 1 || server.Env[0].Name != "PENPOC_AGENT_TURN" || server.Env[0].Value != "turn-1" {
					return fmt.Errorf("unexpected MCP server %+v", server)
				}
			}
			if mode == "auth" {
				if err := send(map[string]any{"jsonrpc": "2.0", "id": request.ID, "error": map[string]any{"code": -32000, "message": "Authentication required"}}); err != nil {
					return err
				}
			} else {
				result := map[string]any{"sessionId": "test", "modes": map[string]any{
					"currentModeId": "agent", "availableModes": []map[string]string{{"id": "agent", "name": "Agent"}, {"id": "read-only", "name": "Read only"}},
				}}
				if mode == "config" || mode == "options" {
					result["configOptions"] = []map[string]any{
						{"type": "select", "id": "model", "name": "Model", "category": "model", "currentValue": "default", "options": []map[string]string{{"value": "default", "name": "Default"}, {"value": "fast", "name": "Fast"}}},
						{"type": "select", "id": "effort", "name": "Effort", "category": "thought_level", "currentValue": "medium", "options": []map[string]any{
							{"group": "levels", "name": "Levels", "options": []map[string]string{{"value": "medium", "name": "Medium"}, {"value": "high", "name": "High"}}},
						}},
					}
				}
				if err := respond(request.ID, result); err != nil {
					return err
				}
			}
		case "session/set_config_option":
			var params struct {
				ConfigID string `json:"configId"`
				Value    string `json:"value"`
			}
			if err := json.Unmarshal(request.Params, &params); err != nil {
				return err
			}
			configured[params.ConfigID] = params.Value
			if err := respond(request.ID, map[string]any{"configOptions": []any{}}); err != nil {
				return err
			}
		case "session/set_mode":
			var params acp.SetSessionModeRequest
			if err := json.Unmarshal(request.Params, &params); err != nil || params.ModeId != "read-only" {
				return errors.New("client did not select read-only mode")
			}
			readOnly = true
			if err := respond(request.ID, map[string]any{}); err != nil {
				return err
			}
		case "session/prompt":
			if !readOnly {
				return errors.New("prompt sent before selecting read-only mode")
			}
			promptID = request.ID
			if mode == "config" && (configured["model"] != "fast" || configured["effort"] != "high") {
				return fmt.Errorf("prompt sent without the chosen model and effort: %v", configured)
			}
			var params acp.PromptRequest
			if err := json.Unmarshal(request.Params, &params); err != nil {
				return err
			}
			if params.SessionId != "test" || len(params.Prompt) == 0 || params.Prompt[0].Text == nil || !strings.Contains(params.Prompt[0].Text.Text, "A real request") {
				return errors.New("prompt context missing")
			}
			if mode == "image" {
				if len(params.Prompt) != 2 || params.Prompt[1].Image == nil || params.Prompt[1].Image.MimeType != "image/png" {
					return errors.New("image content missing")
				}
				if data, err := base64.StdEncoding.DecodeString(params.Prompt[1].Image.Data); err != nil || len(data) == 0 {
					return errors.New("image bytes missing")
				}
			}
			if mode == "cancel" || mode == "ignore-cancel" {
				if err := os.WriteFile(os.Getenv("PENPOC_TEST_ACP_MARKER"), []byte("prompt received"), 0600); err != nil {
					return err
				}
			} else if mode == "permission" {
				if err := askPermission("permission-penpoc", "mcp__penpoc__execute"); err != nil {
					return err
				}
			} else if err := finish(); err != nil {
				return err
			}
		case "session/cancel":
			if err := os.WriteFile(os.Getenv("PENPOC_TEST_ACP_MARKER")+".cancelled", []byte("cancel received"), 0600); err != nil {
				return err
			}
			if mode == "ignore-cancel" {
				select {}
			}
			if err := respond(promptID, map[string]any{"stopReason": "cancelled"}); err != nil {
				return err
			}
		case "":
			switch string(request.ID) {
			case `"permission-penpoc"`:
				if !strings.Contains(string(request.Result), `"optionId":"allow"`) {
					return errors.New("Penpoc's own tool was not allowed")
				}
				if err := askPermission("permission-shell", "Run a command"); err != nil {
					return err
				}
			case `"permission-shell"`:
				if !strings.Contains(string(request.Result), `"cancelled"`) {
					return errors.New("other tool permission was not denied")
				}
				if err := finish(); err != nil {
					return err
				}
			default:
				return fmt.Errorf("unexpected response %s", request.ID)
			}
		default:
			return fmt.Errorf("unexpected ACP method %q", request.Method)
		}
	}
	return scanner.Err()
}
