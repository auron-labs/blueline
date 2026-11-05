package main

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

func fakeACPAgent(t *testing.T, mode string) agentProvider {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PENPOC_TEST_ACP", mode)
	return agentProvider{name: "Test ACP", executable: executable, args: []string{"-test.run=^TestACPHelperProcess$"}}
}

func TestAgentACP(t *testing.T) {
	for _, tc := range []struct{ mode, wantError string }{
		{"success", ""},
		{"permission", ""},
		{"auth", "sign in with this agent's CLI"},
		{"protocol", "unsupported ACP protocol version"},
		{"malformed", "invalid agent response"},
		{"incomplete", "incomplete response"},
		{"max_tokens", "max_tokens"},
		{"temporary-path", "temporary asset path"},
		{"exit", "agent startup failed"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			provider := fakeACPAgent(t, tc.mode)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			reply, err := runACPAgent(ctx, provider, "A real request", "")
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Fatalf("error=%v, want %q", err, tc.wantError)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			before, _ := NewDocument().Bytes()
			candidate, err := parseAgentDocument(reply.Document, before, "")
			if err != nil {
				t.Fatal(err)
			}
			ws := NewWorkspace(NewDocument())
			if changed, err := applyAgentDocument(ws, before, "", candidate); err != nil || !changed || ws.Doc.Find("blue") == nil {
				t.Fatalf("proposal not applied: changed=%v err=%v", changed, err)
			}
			if ws.UndoLabel() != "Agent changes" || reply.Summary != "Added a blue rectangle" {
				t.Fatalf("reply=%+v, undo=%q", reply, ws.UndoLabel())
			}
		})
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
			_, err := runACPAgent(ctx, provider, "A real request", path)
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
			go func() { _, err := runACPAgent(ctx, provider, "A real request", ""); done <- err }()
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
	for _, text := range []string{strings.Repeat("x", agentLimit*2), "x"} {
		_ = client.SessionUpdate(ctx, acp.SessionNotification{SessionId: "test", Update: acp.UpdateAgentMessageText(text)})
	}
	if context.Cause(ctx) == nil || !strings.Contains(context.Cause(ctx).Error(), "32 MiB") || client.text.Len() != agentLimit*2 {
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
	scanner.Buffer(make([]byte, 4096), agentLimit*8)
	encoder := json.NewEncoder(os.Stdout)
	send := func(message any) error { return encoder.Encode(message) }
	respond := func(id json.RawMessage, result any) error {
		return send(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	}
	var promptID json.RawMessage
	readOnly := false
	finish := func() error {
		doc := `{"version":"2.22","children":[{"id":"blue","type":"rectangle","width":120,"height":80,"fill":"#0000FF"}]}`
		if mode == "temporary-path" {
			cwd, _ := os.Getwd()
			doc = `{"asset":"` + cwd + `/asset.png"}`
		}
		raw, _ := json.Marshal(agentReply{Summary: "Added a blue rectangle", Document: doc})
		switch mode {
		case "malformed":
			raw = []byte("not JSON")
		case "incomplete":
			raw = []byte(`{"summary":"missing document"}`)
		}
		for _, chunk := range []struct{ session, kind, text string }{
			{"other", "agent_message_chunk", "ignore unrelated session"},
			{"test", "agent_thought_chunk", "ignore reasoning"},
			{"test", "agent_message_chunk", string(raw[:len(raw)/2])},
			{"test", "agent_message_chunk", string(raw[len(raw)/2:])},
		} {
			if err := send(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{
				"sessionId": chunk.session, "update": map[string]any{"sessionUpdate": chunk.kind, "content": map[string]any{"type": "text", "text": chunk.text}},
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
			if params.Cwd != cwd || !strings.HasPrefix(filepath.Base(cwd), "penpoc-agent-") || len(params.McpServers) != 0 {
				return errors.New("session was not isolated from the document workspace")
			}
			if mode == "auth" {
				if err := send(map[string]any{"jsonrpc": "2.0", "id": request.ID, "error": map[string]any{"code": -32000, "message": "Authentication required"}}); err != nil {
					return err
				}
			} else if err := respond(request.ID, map[string]any{"sessionId": "test", "modes": map[string]any{
				"currentModeId": "agent", "availableModes": []map[string]string{{"id": "agent", "name": "Agent"}, {"id": "read-only", "name": "Read only"}},
			}}); err != nil {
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
				if err := send(map[string]any{"jsonrpc": "2.0", "id": "permission", "method": "session/request_permission", "params": map[string]any{
					"sessionId": "test", "toolCall": map[string]any{"toolCallId": "shell", "title": "Run a command"},
					"options": []map[string]string{{"optionId": "allow", "name": "Allow", "kind": "allow_once"}},
				}}); err != nil {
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
			if string(request.ID) != `"permission"` || !strings.Contains(string(request.Result), `"cancelled"`) {
				return errors.New("tool permission was not denied")
			}
			if err := finish(); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unexpected ACP method %q", request.Method)
		}
	}
	return scanner.Err()
}
