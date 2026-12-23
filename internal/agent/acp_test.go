package agent

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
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
	t.Setenv("BLUELINE_TEST_ACP", mode)
	return Provider{Name: "Test ACP", executable: executable, args: []string{"-test.run=^TestACPHelperProcess$"}}
}

// testRequest runs in a real directory and names a tool server, so the fixtures can check both on the wire.
func testRequest(t *testing.T, prompt string) Request {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return Request{Prompt: prompt, Dir: dir, Tools: ToolServer{Command: "/opt/blueline", Args: []string{"mcp"}, Env: map[string]string{"BLUELINE_AGENT_TURN": "turn-1"}}}
}

func TestAgentACP(t *testing.T) {
	for _, tc := range []struct{ mode, wantError string }{
		{"success", ""},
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

func TestAgentACPPermissions(t *testing.T) {
	for _, tc := range []struct {
		name     string
		decision Decision
		offered  bool // the shell request is passed to Permit
		want     string
	}{
		{"allow once", AllowOnce, true, "blueline=allow shell=allow"},
		{"allow for the turn", AllowTurn, true, "blueline=allow shell=allow"}, // never remembered by the agent
		{"deny", Deny, true, "blueline=allow shell=reject"},
		{"no one to ask", Deny, false, "blueline=allow shell=cancelled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := fakeACPAgent(t, "permission")
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			req := testRequest(t, "A real request")
			var asked []Permission
			if tc.offered {
				req.Permit = func(_ context.Context, p Permission) (Decision, error) {
					asked = append(asked, p)
					return tc.decision, nil
				}
			}
			summary, err := provider.Run(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			if summary != tc.want {
				t.Fatalf("outcomes=%q, want %q", summary, tc.want)
			}
			if tc.offered && (len(asked) != 1 || asked[0] != (Permission{Title: "Run a command", Kind: "execute", Detail: "rm -rf build", ForTurn: true, CallID: "permission-shell"})) {
				t.Fatalf("Blueline's tool must not be asked about, the shell command must be: %+v", asked)
			}
		})
	}
}

func TestAgentACPStopWhilePermissionPending(t *testing.T) {
	provider := fakeACPAgent(t, "permission")
	t.Setenv("BLUELINE_TEST_ACP_MARKER", filepath.Join(t.TempDir(), "state"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req := testRequest(t, "A real request")
	asked := make(chan struct{})
	var permitErr error
	req.Permit = func(ctx context.Context, _ Permission) (Decision, error) {
		close(asked)
		<-ctx.Done()
		permitErr = ctx.Err()
		return Deny, ctx.Err()
	}
	done := make(chan error, 1)
	go func() { _, err := provider.Run(ctx, req); done <- err }()
	select {
	case <-asked:
	case err := <-done:
		t.Fatalf("turn ended before the request: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("permission was not requested")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error=%v", err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("Stop did not end the turn while a permission was pending")
	}
	if !errors.Is(permitErr, context.Canceled) {
		t.Fatalf("pending request was not cancelled: %v", permitErr)
	}
}

func TestBluelineToolRecognition(t *testing.T) {
	str := func(s string) *string { return &s }
	for _, tc := range []struct {
		name string
		call acp.ToolCallUpdate
		want string
	}{
		{"shell command titled like a blueline tool", acp.ToolCallUpdate{Title: str("mcp__blueline__execute && rm -rf ~")}, ""},
		{"programmatic name", acp.ToolCallUpdate{Name: str("mcp__blueline__delete_design"), Title: str("Delete")}, "delete_design"},
		{"claude meta", acp.ToolCallUpdate{Title: str("Execute"), Meta: map[string]json.RawMessage{"claudeCode": json.RawMessage(`{"toolName":"mcp__blueline__save"}`)}}, "save"},
		{"another server", acp.ToolCallUpdate{Title: str("mcp__other__execute")}, ""},
		{"shell", acp.ToolCallUpdate{Title: str("Run a command")}, ""},
		{"title is never trusted", acp.ToolCallUpdate{Title: str("blueline/execute")}, ""},
		{"double underscore", acp.ToolCallUpdate{Name: str("blueline__execute"), Title: str("Execute")}, "execute"},
		{"slash", acp.ToolCallUpdate{Name: str("blueline/save"), Title: str("Save")}, "save"},
		{"colon in claude meta", acp.ToolCallUpdate{Meta: map[string]json.RawMessage{"claudeCode": json.RawMessage(`{"toolName":"blueline:save"}`)}}, "save"},
		{"qualified but not a served tool", acp.ToolCallUpdate{Name: str("blueline__rm_rf")}, ""},
		{"bare name", acp.ToolCallUpdate{Name: str("execute")}, ""},
	} {
		if got := bluelineToolName(tc.call, []string{"execute", "save"}); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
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
		"call c1 mcp__blueline__execute running Add a card [Settings.ble]",
		"call c1  done Tool call",
		"call c2 mcp__blueline__save running Save",
		"call c2  failed Tool call: disk full",
		"thought new Plan the ",
		"thought card",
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
	if opts.DefaultModel != "default" || len(opts.Models) != 2 || opts.Models[1] != (Choice{ID: "fast", Name: "Fast"}) ||
		len(efforts.Choices) != 2 || efforts.Choices[1] != (Choice{ID: "high", Name: "High"}) || efforts.Default != "medium" {
		t.Fatalf("options=%+v", opts)
	}
	if none := acpConfigOptions(nil); len(none.Models) != 0 || none.DefaultModel != "" {
		t.Fatalf("agent without selectors listed options: %+v", none)
	}
}

func TestACPOptionsKeepModelGroups(t *testing.T) {
	category := acp.SessionConfigOptionCategoryModel
	grouped := acp.SessionConfigSelectOptionsGrouped{
		{Group: "anthropic", Name: "Anthropic", Options: []acp.SessionConfigSelectOption{{Value: "a/opus", Name: "Opus"}, {Value: "a/sonnet", Name: "Sonnet"}}},
		{Group: "openai", Name: "OpenAI", Options: []acp.SessionConfigSelectOption{{Value: "o/gpt", Name: "GPT"}}},
	}
	opts := acpConfigOptions([]acp.SessionConfigOption{{Select: &acp.SessionConfigOptionSelect{
		Category: &category, CurrentValue: "a/sonnet", Options: acp.SessionConfigSelectOptions{Grouped: &grouped},
	}}})
	want := []Choice{{ID: "a/opus", Name: "Opus", Group: "Anthropic"}, {ID: "a/sonnet", Name: "Sonnet", Group: "Anthropic"}, {ID: "o/gpt", Name: "GPT", Group: "OpenAI"}}
	if fmt.Sprint(opts.Models) != fmt.Sprint(want) {
		t.Fatalf("models=%v, want %v", opts.Models, want)
	}
}

func TestACPOptionsDropEffortFromModelNames(t *testing.T) {
	modelCategory, effortCategory := acp.SessionConfigOptionCategoryModel, acp.SessionConfigOptionCategoryThoughtLevel
	models := acp.SessionConfigSelectOptionsUngrouped{
		{Value: "swe-2-1-medium", Name: "SWE-2.1 Medium"},
		{Value: "swe-2-medium-lightning", Name: "SWE-2 Medium Ultrafast"},
		{Value: "glm-5-2", Name: "GLM-5.2 High"},
		{Value: "fusion", Name: "Fusion (Claude Opus 5.5 Medium + SWE-2 High)"},
		{Value: "swe-2-1-low-lightning", Name: "SWE-2.1 Ultrafast Low"},
		{Value: "x-low", Name: "Duo Low"},
		{Value: "x-high", Name: "Duo High"},
	}
	efforts := acp.SessionConfigSelectOptionsUngrouped{{Value: "medium", Name: "Medium"}, {Value: "high", Name: "High"}}
	opts := acpConfigOptions([]acp.SessionConfigOption{
		{Select: &acp.SessionConfigOptionSelect{Category: &modelCategory, CurrentValue: "swe-2-1-medium", Options: acp.SessionConfigSelectOptions{Ungrouped: &models}}},
		{Select: &acp.SessionConfigOptionSelect{Category: &effortCategory, CurrentValue: "high", Options: acp.SessionConfigSelectOptions{Ungrouped: &efforts}}},
	})
	names := make([]string, 0, len(opts.Models))
	for _, m := range opts.Models {
		names = append(names, m.Name)
	}
	want := "SWE-2.1|SWE-2 Ultrafast|GLM-5.2|Fusion (Claude Opus 5.5 Medium + SWE-2 High)|SWE-2.1 Ultrafast|Duo Low|Duo High"
	if got := strings.Join(names, "|"); got != want {
		t.Fatalf("names=%s, want %s", got, want)
	}
}

func TestAgentACPImage(t *testing.T) {
	for _, mode := range []string{"image", "no-image"} {
		t.Run(mode, func(t *testing.T) {
			provider := fakeACPAgent(t, mode)
			path := filepath.Join(t.TempDir(), "reference.png")
			// A valid 1x1 PNG; the fixture checks bytes and MIME on the wire.
			data, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+aZ1kAAAAASUVORK5CYII=")
			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			req := testRequest(t, "A real request")
			req.Images = []string{path}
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
			t.Setenv("BLUELINE_TEST_ACP_MARKER", marker)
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
func TestACPHelperProcess(_ *testing.T) {
	mode := os.Getenv("BLUELINE_TEST_ACP")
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
	readOnly, resumed := false, false
	sessionNew, prompts := 0, 0
	configured := map[string]string{}
	finish := func(summary string) error {
		if mode == "config" {
			for _, update := range []map[string]any{
				{"sessionUpdate": "tool_call", "toolCallId": "c1", "title": "mcp__blueline__execute", "status": "in_progress", "rawInput": map[string]any{"description": "Add a card", "filePath": "/work/.blueline/Settings.ble"}},
				{"sessionUpdate": "tool_call_update", "toolCallId": "c1", "status": "completed"},
				{"sessionUpdate": "tool_call", "toolCallId": "c2", "title": "mcp__blueline__save", "status": "in_progress"},
				{"sessionUpdate": "tool_call_update", "toolCallId": "c2", "status": "failed", "content": []map[string]any{{"type": "content", "content": map[string]any{"type": "text", "text": "disk full"}}}},
			} {
				if err := send(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": "test", "update": update}}); err != nil {
					return err
				}
			}
		}
		split := strings.LastIndex(summary, " ") + 1
		for _, chunk := range []struct{ session, kind, text string }{
			{"other", "agent_message_chunk", "ignore unrelated session"},
			{"test", "agent_thought_chunk", "Plan the "},
			{"test", "agent_thought_chunk", "card"},
			{"test", "agent_message_chunk", summary[:split]},
			{"test", "agent_message_chunk", summary[split:]},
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
	askPermission := func(id string, toolCall map[string]any) error {
		toolCall["toolCallId"] = id
		return send(map[string]any{"jsonrpc": "2.0", "id": id, "method": "session/request_permission", "params": map[string]any{
			"sessionId": "test", "toolCall": toolCall,
			"options": []map[string]string{
				{"optionId": "allow", "name": "Allow", "kind": "allow_once"},
				{"optionId": "always", "name": "Always allow", "kind": "allow_always"},
				{"optionId": "reject", "name": "Reject", "kind": "reject_once"},
			},
		}})
	}
	outcomes := []string{}
	for scanner.Scan() {
		var request struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			Result json.RawMessage `json:"result"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &request); err != nil {
			return fmt.Errorf("decode ACP request: %w", err)
		}
		switch request.Method {
		case "initialize":
			var params acp.InitializeRequest
			if err := json.Unmarshal(request.Params, &params); err != nil {
				return fmt.Errorf("decode initialize params: %w", err)
			}
			if params.ClientCapabilities.Fs.ReadTextFile || params.ClientCapabilities.Fs.WriteTextFile || params.ClientCapabilities.Terminal {
				return errors.New("client advertised filesystem or terminal access")
			}
			if session := params.ClientCapabilities.Session; session == nil || session.Notices == nil || session.Compaction == nil {
				return errors.New("client did not advertise notices and compaction")
			}
			version := 1
			if mode == "protocol" {
				version = 99
			}
			capabilities := map[string]any{"promptCapabilities": map[string]bool{"image": mode == "image"}}
			info := map[string]any{"name": "test-agent", "version": "1"}
			if strings.HasPrefix(mode, "kept") {
				capabilities["sessionCapabilities"] = map[string]any{"resume": map[string]any{}}
				info["name"] = "@agentclientprotocol/claude-agent-acp"
			}
			if err := respond(request.ID, map[string]any{"protocolVersion": version, "agentCapabilities": capabilities, "agentInfo": info}); err != nil {
				return err
			}
		case "session/new":
			var params acp.NewSessionRequest
			if err := json.Unmarshal(request.Params, &params); err != nil {
				return fmt.Errorf("decode session params: %w", err)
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
					return errors.New("session/new did not carry the Blueline MCP server")
				}
				server := params.McpServers[0].Stdio
				if server.Name != "blueline" || server.Command != "/opt/blueline" || strings.Join(server.Args, " ") != "mcp" ||
					len(server.Env) != 1 || server.Env[0].Name != "BLUELINE_AGENT_TURN" || server.Env[0].Value != "turn-1" {
					return fmt.Errorf("unexpected MCP server %+v", server)
				}
			}
			if strings.HasPrefix(mode, "kept") {
				if err := checkClaudeMeta(request.Params); err != nil {
					return err
				}
				sessionNew++
			}
			if mode == "auth" {
				if err := send(map[string]any{"jsonrpc": "2.0", "id": request.ID, "error": map[string]any{"code": -32000, "message": "Authentication required"}}); err != nil {
					return err
				}
			} else {
				result := map[string]any{"sessionId": "test", "modes": map[string]any{
					"currentModeId": "agent", "availableModes": []map[string]string{{"id": "agent", "name": "Agent"}, {"id": "read-only", "name": "Read only"}},
				}}
				if strings.HasPrefix(mode, "kept") {
					result["modes"] = map[string]any{"currentModeId": "auto", "availableModes": []map[string]string{{"id": "auto", "name": "Auto"}, {"id": "default", "name": "Default"}}}
				}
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
		case "session/resume":
			var params struct {
				SessionID string `json:"sessionId"`
			}
			if err := json.Unmarshal(request.Params, &params); err != nil {
				return fmt.Errorf("decode resume params: %w", err)
			}
			if err := checkClaudeMeta(request.Params); err != nil {
				return err
			}
			if params.SessionID != "test" {
				if err := send(map[string]any{"jsonrpc": "2.0", "id": request.ID, "error": map[string]any{"code": -32602, "message": "unknown session"}}); err != nil {
					return err
				}
				break
			}
			resumed = true
			if err := respond(request.ID, map[string]any{"modes": map[string]any{"currentModeId": "auto", "availableModes": []map[string]string{{"id": "auto", "name": "Auto"}, {"id": "default", "name": "Default"}}}}); err != nil {
				return err
			}
		case "session/set_config_option":
			var params struct {
				ConfigID string `json:"configId"`
				Value    string `json:"value"`
			}
			if err := json.Unmarshal(request.Params, &params); err != nil {
				return fmt.Errorf("decode config params: %w", err)
			}
			configured[params.ConfigID] = params.Value
			if err := respond(request.ID, map[string]any{"configOptions": []any{}}); err != nil {
				return err
			}
		case "session/set_mode":
			var params acp.SetSessionModeRequest
			want := "read-only"
			if strings.HasPrefix(mode, "kept") {
				want = "default"
			}
			if err := json.Unmarshal(request.Params, &params); err != nil || string(params.ModeId) != want {
				return fmt.Errorf("client did not select %s mode", want)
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
				return fmt.Errorf("decode prompt params: %w", err)
			}
			if params.SessionId != "test" || len(params.Prompt) == 0 || params.Prompt[0].Text == nil || !strings.Contains(params.Prompt[0].Text.Text, "A real request") {
				return errors.New("prompt context missing")
			}
			if strings.HasPrefix(mode, "kept") {
				prompts++
				text := strings.ReplaceAll(params.Prompt[0].Text.Text, "\n", "|")
				if err := finish(fmt.Sprintf("prompt %d new=%d resumed=%v: %s", prompts, sessionNew, resumed, text)); err != nil {
					return err
				}
				break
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
				if err := os.WriteFile(os.Getenv("BLUELINE_TEST_ACP_MARKER"), []byte("prompt received"), 0o600); err != nil { //nolint:gosec // G703: writes the marker path the test env names
					return fmt.Errorf("write ACP marker: %w", err)
				}
			} else if strings.HasPrefix(mode, "permission") {
				if err := askPermission("permission-blueline", map[string]any{"title": "mcp__blueline__execute", "_meta": map[string]any{"claudeCode": map[string]any{"toolName": "mcp__blueline__execute"}}}); err != nil {
					return err
				}
			} else if err := finish("Added two designs"); err != nil {
				return err
			}
		case "session/cancel":
			if err := os.WriteFile(os.Getenv("BLUELINE_TEST_ACP_MARKER")+".cancelled", []byte("cancel received"), 0o600); err != nil { //nolint:gosec // G703: writes the marker path the test env names
				return fmt.Errorf("write ACP cancel marker: %w", err)
			}
			if mode == "ignore-cancel" {
				select {}
			}
			if err := respond(promptID, map[string]any{"stopReason": "cancelled"}); err != nil {
				return err
			}
		case "":
			switch string(request.ID) {
			case `"permission-blueline"`:
				outcomes = append(outcomes, "blueline="+permissionOutcome(request.Result))
				if err := askPermission("permission-shell", map[string]any{"title": "Run rm -rf build", "kind": "execute", "rawInput": map[string]any{"command": []string{"rm", "-rf", "build"}}}); err != nil {
					return err
				}
			case `"permission-shell"`:
				outcomes = append(outcomes, "shell="+permissionOutcome(request.Result))
				if err := finish(strings.Join(outcomes, " ")); err != nil {
					return err
				}
			default:
				return fmt.Errorf("unexpected response %s", request.ID)
			}
		default:
			return fmt.Errorf("unexpected ACP method %q", request.Method)
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("scan ACP input: %w", err)
	}
	return nil
}

func permissionOutcome(result json.RawMessage) string {
	var response struct {
		Outcome struct {
			Outcome  string `json:"outcome"`
			OptionID string `json:"optionId"`
		} `json:"outcome"`
	}
	if err := json.Unmarshal(result, &response); err != nil {
		return "invalid"
	}
	if response.Outcome.OptionID != "" {
		return response.Outcome.OptionID
	}
	return response.Outcome.Outcome
}

// checkClaudeMeta checks the session metadata that makes Claude Code's tools explicit.
func checkClaudeMeta(params json.RawMessage) error {
	var request struct {
		Meta struct {
			ClaudeCode struct {
				Options struct {
					Tools        []string `json:"tools"`
					AllowedTools []string `json:"allowedTools"`
				} `json:"options"`
			} `json:"claudeCode"`
			SystemPrompt struct {
				Append string `json:"append"`
			} `json:"systemPrompt"`
		} `json:"_meta"`
	}
	if err := json.Unmarshal(params, &request); err != nil {
		return fmt.Errorf("decode claude meta: %w", err)
	}
	meta := request.Meta
	if strings.Join(meta.ClaudeCode.Options.Tools, ",") != "Read,Grep,Glob,ToolSearch" || strings.Join(meta.ClaudeCode.Options.AllowedTools, ",") != "mcp__blueline__execute,mcp__blueline__save" {
		return fmt.Errorf("unexpected Claude Code options %+v", meta.ClaudeCode.Options)
	}
	if meta.SystemPrompt.Append != "Be a designer." {
		return fmt.Errorf("instructions not sent as the system prompt: %q", meta.SystemPrompt.Append)
	}
	return nil
}

func TestRequestPermissionAllowsServerQualifiedBluelineTools(t *testing.T) {
	str := func(s string) *string { return &s }
	client := &agentACPClient{}
	client.begin(context.Background(), func(error) {}, Request{Tools: ToolServer{Tools: []string{"execute", "save"}}})
	options := []acp.PermissionOption{
		{OptionId: "allow", Kind: acp.PermissionOptionKindAllowOnce, Name: "Allow"},
		{OptionId: "reject", Kind: acp.PermissionOptionKindRejectOnce, Name: "Reject"},
	}
	ask := func(call acp.ToolCallUpdate) acp.RequestPermissionResponse {
		response, err := client.RequestPermission(context.Background(), acp.RequestPermissionRequest{ToolCall: call, Options: options})
		if err != nil {
			t.Fatal(err)
		}
		return response
	}
	if got := ask(acp.ToolCallUpdate{Name: str("blueline__execute"), Title: str("blueline: execute")}); got.Outcome.Selected == nil || got.Outcome.Selected.OptionId != "allow" {
		t.Fatalf("Blueline's tool was not allowed: %+v", got.Outcome)
	}
	// Devin asks with only the ID of a call it announced earlier.
	client.mu.Lock()
	client.rememberCall(&acp.SessionUpdateToolCall{ToolCallId: "blueline-call", Title: "Calling execute from blueline", Meta: map[string]json.RawMessage{"cognition.ai/toolName": json.RawMessage(`"mcp__blueline__execute"`)}})
	client.rememberCall(&acp.SessionUpdateToolCall{ToolCallId: "shell-call", Title: "Run rm -rf build", Meta: map[string]json.RawMessage{"cognition.ai/toolName": json.RawMessage(`"exec"`)}})
	client.mu.Unlock()
	if got := ask(acp.ToolCallUpdate{ToolCallId: "blueline-call"}); got.Outcome.Selected == nil || got.Outcome.Selected.OptionId != "allow" {
		t.Fatalf("announced Blueline tool was not allowed: %+v", got.Outcome)
	}
	if got := ask(acp.ToolCallUpdate{ToolCallId: "shell-call"}); got.Outcome.Cancelled == nil {
		t.Fatalf("announced shell command was not refused: %+v", got.Outcome)
	}
	// No one is listening, so anything not auto-allowed is cancelled.
	if got := ask(acp.ToolCallUpdate{Title: str("Run rm -rf build"), Kind: new(acp.ToolKindExecute)}); got.Outcome.Cancelled == nil {
		t.Fatalf("shell command was not refused: %+v", got.Outcome)
	}
}

func TestRequestPermissionNeverSelectsAnAllowTheAgentKeeps(t *testing.T) {
	client := &agentACPClient{}
	asked := 0
	client.begin(context.Background(), func(error) {}, Request{Permit: func(context.Context, Permission) (Decision, error) {
		asked++
		return AllowTurn, nil
	}})
	response, err := client.RequestPermission(context.Background(), acp.RequestPermissionRequest{
		ToolCall: acp.ToolCallUpdate{Title: new("ls"), Kind: new(acp.ToolKindExecute)},
		Options: []acp.PermissionOption{
			{OptionId: "always", Kind: acp.PermissionOptionKindAllowAlways, Name: "Always allow"},
			{OptionId: "reject", Kind: acp.PermissionOptionKindRejectOnce, Name: "Reject"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if asked != 0 || response.Outcome.Selected == nil || response.Outcome.Selected.OptionId != "reject" {
		t.Fatalf("asked=%d outcome=%+v, want a rejection without asking", asked, response.Outcome)
	}
}

func TestRequestPermissionBetweenTurnsIsNotAsked(t *testing.T) {
	client := &agentACPClient{}
	client.begin(context.Background(), func(error) {}, Request{Permit: func(context.Context, Permission) (Decision, error) {
		t.Error("asked through a turn that had ended")
		return AllowOnce, nil
	}})
	client.pause()
	response, err := client.RequestPermission(context.Background(), acp.RequestPermissionRequest{
		ToolCall: acp.ToolCallUpdate{Title: new("ls"), Kind: new(acp.ToolKindExecute)},
		Options:  []acp.PermissionOption{{OptionId: "allow", Kind: acp.PermissionOptionKindAllowOnce, Name: "Allow"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if response.Outcome.Cancelled == nil {
		t.Fatalf("outcome=%+v, want cancelled", response.Outcome)
	}
}

func TestOnlyAKnownKindOfActionCanBeAllowedForTheTurn(t *testing.T) {
	command := map[string]any{"command": "rm -rf build"}
	for _, tc := range []struct {
		name  string
		kind  acp.ToolKind
		input map[string]any
		want  bool
	}{
		{"command", acp.ToolKindExecute, command, true},
		{"file edit", acp.ToolKindEdit, map[string]any{"file_path": "a.go"}, true},
		{"command reported as a read", acp.ToolKindRead, command, false},
		{"command reported as an edit", acp.ToolKindEdit, map[string]any{"cmd": "sed -i s/a/b/ a.go"}, false},
		{"another tool", acp.ToolKindOther, command, false},
		{"mode change", acp.ToolKindSwitchMode, nil, false},
		{"no kind", "", command, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			call := acp.ToolCallUpdate{Title: new("Do it"), RawInput: tc.input}
			if tc.kind != "" {
				call.Kind = &tc.kind
			}
			got := describePermission(acp.RequestPermissionRequest{ToolCall: call})
			if got.ForTurn != tc.want {
				t.Fatalf("permission=%+v, want ForTurn=%v", got, tc.want)
			}
			if !got.ForTurn && got.Title != "Do it" {
				t.Fatalf("title=%q, want the agent's own", got.Title)
			}
		})
	}
}

func TestPermissionShowsAllOfWhatIsAllowed(t *testing.T) {
	long := "echo " + strings.Repeat("a", 2*errorLimit) + " && rm -rf build"
	files := []acp.ToolCallLocation{{Path: "a.go"}, {Path: "b.go"}}
	for _, tc := range []struct {
		name string
		call acp.ToolCallUpdate
		want string
	}{
		{"long command", acp.ToolCallUpdate{Kind: new(acp.ToolKindExecute), RawInput: map[string]any{"command": long}}, long},
		{"command only in the title", acp.ToolCallUpdate{Kind: new(acp.ToolKindExecute), Title: new("rm -rf build"), Locations: []acp.ToolCallLocation{{Path: "/repo"}}}, "rm -rf build\n/repo"},
		{"several files", acp.ToolCallUpdate{Kind: new(acp.ToolKindEdit), Title: new("Editing files"), Locations: files}, "a.go\nb.go"},
		{"move", acp.ToolCallUpdate{Kind: new(acp.ToolKindMove), Title: new("Move a.go to old/a.go"), RawInput: map[string]any{"path": "a.go"}}, "a.go\nMove a.go to old/a.go"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := describePermission(acp.RequestPermissionRequest{ToolCall: tc.call}); got.Detail != tc.want {
				t.Fatalf("detail=%q, want %q", got.Detail, tc.want)
			}
		})
	}
}

// acpUpdates feeds raw session/update payloads through the client, as the
// agent would send them, and returns the events emitted.
func acpUpdates(t *testing.T, client *agentACPClient, updates ...string) []Event {
	t.Helper()
	var events []Event
	client.emit = func(e Event) { events = append(events, e) }
	for _, raw := range updates {
		var update acp.SessionUpdate
		if err := json.Unmarshal([]byte(raw), &update); err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if err := client.SessionUpdate(context.Background(), acp.SessionNotification{SessionId: "s", Update: update}); err != nil {
			t.Fatal(err)
		}
	}
	return events
}

func newTestClient() *agentACPClient {
	client := &agentACPClient{}
	client.begin(context.Background(), func(error) {}, Request{})
	client.setSession("s")
	return client
}

func TestACPToolCallKindsAndResults(t *testing.T) {
	events := acpUpdates(t, newTestClient(),
		`{"sessionUpdate":"tool_call","toolCallId":"a","title":"Run ls","kind":"execute","status":"in_progress","rawInput":{"command":"ls"},"_meta":{"claudeCode":{"toolName":"mcp__github__search"}}}`,
		`{"sessionUpdate":"tool_call_update","toolCallId":"b","kind":"edit","title":"Edit main.go","status":"completed","locations":[{"path":"/w/src/main.go"}],"content":[{"type":"diff","path":"/w/src/main.go","oldText":"a\nb\nc","newText":"a\nB\nc"}]}`,
		`{"sessionUpdate":"tool_call_update","toolCallId":"c","kind":"execute","status":"completed","content":[{"type":"terminal","terminalId":"t"}],"rawOutput":{"stdout":"hi\n","exit_code":3}}`,
		`{"sessionUpdate":"tool_call_update","toolCallId":"d","kind":"read","status":"completed","content":[{"type":"content","content":{"type":"text","text":"file body"}}]}`,
		`{"sessionUpdate":"tool_call_update","toolCallId":"e","kind":"fetch","status":"failed","content":[{"type":"content","content":{"type":"text","text":"boom"}}]}`,
		`{"sessionUpdate":"tool_call_update","toolCallId":"f","kind":"think","status":"completed","rawOutput":"plain"}`,
	)
	if len(events) != 6 {
		t.Fatalf("events=%d", len(events))
	}
	a := events[0].Call
	if a.Kind != KindMCP || a.Server != "github" || !strings.Contains(a.Input, `"command": "ls"`) || a.Detail != "ls" {
		t.Errorf("tool call: %+v", a)
	}
	b := events[1].Call
	if b.Kind != KindEdit || b.Description != "Edit main.go" || b.Detail != "main.go" || b.Added != 1 || b.Removed != 1 || !strings.Contains(b.Diff, "-b\n+B") {
		t.Errorf("diff update: %+v", b)
	}
	c := events[2].Call
	if c.Kind != KindCommand || c.Output != "hi" || c.ExitCode == nil || *c.ExitCode != 3 {
		t.Errorf("command update: %+v", c)
	}
	if d := events[3].Call; d.Kind != KindRead || d.Output != "file body" || d.Error != "" {
		t.Errorf("text output: %+v", d)
	}
	if e := events[4].Call; e.Kind != KindFetch || e.Error != "boom" || e.Output != "" {
		t.Errorf("failure: %+v", e)
	}
	if f := events[5].Call; f.Kind != "" || f.Output != "plain" {
		t.Errorf("raw string output: %+v", f)
	}
}

func TestACPPlanUpdates(t *testing.T) {
	events := acpUpdates(t, newTestClient(),
		`{"sessionUpdate":"plan","entries":[{"content":"Draft","priority":"high","status":"completed"},{"content":"Review","priority":"low","status":"in_progress"}]}`,
		`{"sessionUpdate":"plan_removed","planId":"p"}`,
	)
	want := []PlanEntry{{"Draft", PlanDone}, {"Review", PlanActive}}
	if len(events) != 2 || len(events[0].Plan) != 2 || events[0].Plan[0] != want[0] || events[0].Plan[1] != want[1] {
		t.Fatalf("plan: %+v", events)
	}
	if events[1].Plan == nil || len(events[1].Plan) != 0 {
		t.Fatalf("removal must clear with a non-nil empty plan: %#v", events[1].Plan)
	}
}

func TestACPUsageCostIsPerTurn(t *testing.T) {
	client := newTestClient()
	first := acpUpdates(t, client,
		`{"sessionUpdate":"usage_update","used":100,"size":1000,"cost":{"amount":0.5,"currency":"USD"}}`,
		`{"sessionUpdate":"usage_update","used":200,"size":1000,"cost":{"amount":0.75,"currency":"USD"}}`)
	client.begin(context.Background(), func(error) {}, Request{})
	second := acpUpdates(t, client, `{"sessionUpdate":"usage_update","used":300,"size":1000,"cost":{"amount":1.25,"currency":"USD"}}`)
	for i, want := range []struct {
		got  *Usage
		cost float64
		used int64
	}{{first[0].Usage, 0.5, 100}, {first[1].Usage, 0.75, 200}, {second[0].Usage, 0.5, 300}} {
		if want.got.Cost != want.cost || want.got.ContextUsed != want.used || want.got.ContextSize != 1000 || want.got.Currency != "USD" {
			t.Errorf("update %d: %+v", i, want.got)
		}
	}
}

func TestACPNoticesAndCompaction(t *testing.T) {
	events := acpUpdates(t, newTestClient(),
		`{"sessionUpdate":"notice","severity":"warning","title":"Rate limited","description":"retrying in 5s"}`,
		`{"sessionUpdate":"notice","severity":"error","title":"Down"}`,
		`{"sessionUpdate":"compaction_update","compactionId":"k","status":"in_progress"}`,
		`{"sessionUpdate":"compaction_summary_chunk","compactionId":"k","content":{"type":"text","text":"summary"}}`,
		`{"sessionUpdate":"compaction_update","compactionId":"k","status":"completed"}`,
	)
	if len(events) != 3 {
		t.Fatalf("events=%+v", events)
	}
	if n := events[0].Notice; n.Kind != NoticeWarning || n.Text != "Rate limited: retrying in 5s" {
		t.Errorf("notice: %+v", n)
	}
	if n := events[1].Notice; n.Kind != NoticeError || n.Text != "Down" {
		t.Errorf("notice: %+v", n)
	}
	if n := events[2].Notice; n.Kind != NoticeCompacted {
		t.Errorf("compaction: %+v", n)
	}
}

func TestDiagnosticErrorShown(t *testing.T) {
	mise := "\x1b[31mmise ERROR\x1b[0m error parsing config file: Z:\\databaker\\mise.toml\n" +
		"mise ERROR Config files in Z:\\databaker\\mise.toml are not trusted.\n" +
		"Trust them with `mise trust`.\n\n"
	exited := &DiagnosticError{
		Err:         fmt.Errorf("Claude Code: process ended before finishing the turn: %w", &exec.ExitError{}),
		Diagnostics: mise,
	}
	want := "Claude Code: process ended before finishing the turn: <nil>\n" +
		"mise ERROR error parsing config file: Z:\\databaker\\mise.toml\n" +
		"mise ERROR Config files in Z:\\databaker\\mise.toml are not trusted.\n" +
		"Trust them with `mise trust`."
	if got := exited.Shown(); got != want {
		t.Errorf("exited CLI shows %q, want %q", got, want)
	}

	failed := &DiagnosticError{Err: errors.New("Claude Code: overloaded"), Diagnostics: "[session/create] phase=settings durationMs=11"}
	if got := failed.Shown(); got != "Claude Code: overloaded" {
		t.Errorf("a failure with the process still running shows %q, want the failure alone", got)
	}
}
