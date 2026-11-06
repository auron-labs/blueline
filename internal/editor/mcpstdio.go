package editor

// mcpstdio.go implements `penpoc mcp` (AG-01): an MCP server over stdio
// that forwards each tool call to the running app's tool bus. It never
// touches .pen files itself, so edits always go through the open editor.

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"sync/atomic"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

//go:embed mcp_tools.json
var mcpToolsJSON []byte

const mcpInstructions = `This MCP server is for interacting with the Penpoc app and .pen design files (web/mobile apps and websites). Use it to read, generate, and validate designs.

Edit .pen files only through these MCP tools while Penpoc has the project open; do not read or write them directly. Follow each tool's input schema exactly.

Make sure you are aware of the .pen schema and the instructions for the execute tool (read_skill).`

const mcpAppNotRunning = "Penpoc is not running. Open Penpoc with this project, then retry."

var mcpRequestID atomic.Int64

// mcpClientID identifies this server to the app. The in-app agent launches it
// with its turn's token, which lets the app group that turn's edits.
func mcpClientID() string {
	if token := os.Getenv(agentTurnEnv); token != "" {
		return token
	}
	return "penpoc-mcp"
}

// cliMCP serves MCP on stdin/stdout until the client disconnects.
func cliMCP() int {
	server, err := newMCPServer(appSocketPath())
	if err != nil {
		fmt.Fprintln(os.Stderr, "mcp:", err)
		return 1
	}
	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		fmt.Fprintln(os.Stderr, "mcp:", err)
		return 1
	}
	return 0
}

// newMCPServer advertises the bundled tool definitions and relays calls
// to the tool bus socket at sock. initialize and tools/list never touch
// the socket, so they work while the app is closed.
func newMCPServer(sock string) (*mcp.Server, error) {
	var tools []*mcp.Tool
	if err := json.Unmarshal(mcpToolsJSON, &tools); err != nil {
		return nil, fmt.Errorf("bundled tool definitions: %w", err)
	}
	server := mcp.NewServer(
		&mcp.Implementation{Name: "penpoc", Version: "1.0.0"},
		&mcp.ServerOptions{Instructions: mcpInstructions},
	)
	for _, t := range tools {
		name := t.Name
		server.AddTool(t, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return relayToolCall(ctx, sock, name, req.Params.Arguments), nil
		})
	}
	return server, nil
}

// relayToolCall sends one tool_request to the app and converts the
// response into a tool result; failures become isError results so the
// agent sees them rather than a protocol error.
func relayToolCall(ctx context.Context, sock, name string, args json.RawMessage) *mcp.CallToolResult {
	text, err := callToolBus(ctx, sock, name, args)
	if err != nil {
		return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}}}
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

func callToolBus(ctx context.Context, sock, name string, args json.RawMessage) (string, error) {
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "unix", sock)
	if err != nil {
		return "", fmt.Errorf("%s (%v)", mcpAppNotRunning, err)
	}
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { conn.Close() })()

	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	var req toolRequest
	req.Type = "tool_request"
	req.Data.ClientID = mcpClientID()
	req.Data.RequestID = int(mcpRequestID.Add(1))
	req.Data.Name = name
	req.Data.Payload = args
	raw, err := json.Marshal(req)
	if err != nil {
		return "", err
	}
	if _, err := conn.Write(append(raw, '\n')); err != nil {
		return "", fmt.Errorf("send to Penpoc: %w", err)
	}

	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 64<<10), 64<<20)
	if !sc.Scan() {
		if err := sc.Err(); err != nil {
			return "", fmt.Errorf("read from Penpoc: %w", err)
		}
		return "", errors.New("Penpoc closed the connection without replying")
	}
	var resp struct {
		Data struct {
			Result json.RawMessage `json:"result"`
			Error  string          `json:"error"`
		} `json:"data"`
	}
	if err := json.Unmarshal(sc.Bytes(), &resp); err != nil {
		return "", fmt.Errorf("invalid reply from Penpoc: %w", err)
	}
	if resp.Data.Error != "" {
		return "", errors.New(resp.Data.Error)
	}
	// Text results (read_skill) are returned as plain text, not a JSON string.
	var text string
	if json.Unmarshal(resp.Data.Result, &text) == nil {
		return text, nil
	}
	return string(resp.Data.Result), nil
}
