package tools

// mcpstdio.go implements `maquette-cli mcp`: an MCP server over stdio
// that forwards each tool call to the running app's tool bus. It never
// touches .mqt files itself, so edits always go through the open editor.

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"maquette/internal/errreport"
	"maquette/internal/implementation"
	"net"
	"os"
	"sync"
	"sync/atomic"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

//go:embed mcp_tools.json
var mcpToolsJSON []byte

// mcpAppHTML is the MCP Apps view (ui://) that hosts such as T3 Code render
// in place of the get_screenshot, check_design and list_comments calls that
// name it in their _meta.ui.resourceUri.
//
//go:embed mcp_app.html
var mcpAppHTML string

const (
	mcpAppURI      = "ui://maquette/design.html"
	mcpAppMIMEType = "text/html;profile=mcp-app"
)

const mcpInstructions = `This MCP server is for interacting with the Maquette app and .mqt design files (web/mobile apps and websites). Use it to read, generate, and validate designs.

Edit .mqt files only through these MCP tools while Maquette has the project open; do not read or write them directly. Follow each tool's input schema exactly.

Make sure you are aware of the .mqt schema and the instructions for the execute tool (read_skill).`

const mcpAppNotRunning = "Maquette is not running. Open Maquette with this project, then retry."

var mcpRequestID atomic.Int64

// mcpClientID identifies this server to the app. The in-app agent launches it
// with its turn's token, which lets the app group that turn's edits.
func mcpClientID() string {
	if token := os.Getenv(agentTurnEnv); token != "" {
		return token
	}
	return "maquette-mcp"
}

// toolSocketEnv names the tool socket `maquette-cli mcp` relays to, for agents
// started by a headless run, which serves its own rather than the app's.
const toolSocketEnv = "MAQUETTE_TOOL_SOCKET"

// ServeMCP serves the Maquette tools over MCP on stdio until the client
// disconnects, relaying each call to the app's tool socket, or to
// MAQUETTE_TOOL_SOCKET when it is set.
func ServeMCP() error {
	sock := os.Getenv(toolSocketEnv)
	if sock == "" {
		sock = AppSocketPath()
	}
	server, err := newMCPServer(sock, mcpProjectRoot())
	if err != nil {
		return err
	}
	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		err = fmt.Errorf("serve over stdio: %w", err)
		errreport.Capture(err)
		return err
	}
	return nil
}

// mcpProjectRoot is the project this server was started for: the in-app
// agent's, which it names in projectRootEnv, else the one holding the working
// directory, as for a client started from the project's .mcp.json. It is ""
// outside a project.
func mcpProjectRoot() string {
	if root, ok := os.LookupEnv(projectRootEnv); ok {
		return root
	}
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	return implementation.FindProjectRoot(dir)
}

func toolDefinitions() (map[string]*mcp.Tool, error) {
	var listed []*mcp.Tool
	if err := json.Unmarshal(mcpToolsJSON, &listed); err != nil {
		return nil, fmt.Errorf("bundled tool definitions: %w", err)
	}
	definitions := make(map[string]*mcp.Tool, len(listed))
	for _, t := range listed {
		definitions[t.Name] = t
	}
	return definitions, nil
}

// TakesFilePath reports whether the named tool's input has a filePath.
func TakesFilePath(name string) bool { return filePathTools()[name] }

var filePathTools = sync.OnceValue(func() map[string]bool {
	var listed []struct {
		Name        string `json:"name"`
		InputSchema struct {
			Properties map[string]json.RawMessage `json:"properties"`
		} `json:"inputSchema"`
	}
	if err := json.Unmarshal(mcpToolsJSON, &listed); err != nil {
		return nil
	}
	tools := map[string]bool{}
	for _, t := range listed {
		if _, ok := t.InputSchema.Properties["filePath"]; ok {
			tools[t.Name] = true
		}
	}
	return tools
})

// newMCPServer advertises the bundled tool definitions and the MCP App view,
// and relays calls to the tool bus socket at sock. initialize, tools/list and
// resources/read never touch the socket, so they work while the app is closed.
func newMCPServer(sock string) (*mcp.Server, error) {
	definitions, err := toolDefinitions()
	if err != nil {
		return nil, err
	}
	server := mcp.NewServer(
		&mcp.Implementation{Name: "maquette", Version: "1.0.0"},
		&mcp.ServerOptions{Instructions: mcpInstructions},
	)
	tracking := projectRoot != "" && implementation.Enabled(projectRoot)
	for _, name := range toolNames(tracking) {
		definition, ok := definitions[name]
		if !ok {
			return nil, fmt.Errorf("bundled tool definitions: no definition for %s", name)
		}
		server.AddTool(definition, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return relayToolCall(ctx, sock, name, req.Params.Arguments), nil
		})
	}
	server.AddResource(&mcp.Resource{
		URI:         mcpAppURI,
		Name:        "design",
		Title:       "Maquette design",
		Description: "Shows a design's screenshot, binding findings or review comments.",
		MIMEType:    mcpAppMIMEType,
	}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{
			{URI: mcpAppURI, MIMEType: mcpAppMIMEType, Text: mcpAppHTML},
		}}, nil
	})
	return server, nil
}

// relayToolCall sends one tool_request to the app and converts the
// response into a tool result; failures become isError results so the
// agent sees them rather than a protocol error.
func relayToolCall(ctx context.Context, sock, name string, args json.RawMessage) *mcp.CallToolResult {
	content, err := callToolBus(ctx, sock, name, args)
	if err != nil {
		return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}}}
	}
	return &mcp.CallToolResult{Content: content}
}

func callToolBus(ctx context.Context, sock, name string, args json.RawMessage) ([]mcp.Content, error) {
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "unix", sock)
	if err != nil {
		return nil, fmt.Errorf("%s (%w)", mcpAppNotRunning, err)
	}
	defer func() { _ = conn.Close() }()
	defer context.AfterFunc(ctx, func() { _ = conn.Close() })()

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
		return nil, fmt.Errorf("encode tool request: %w", err)
	}
	if _, err := conn.Write(append(raw, '\n')); err != nil {
		return nil, fmt.Errorf("send to Maquette: %w", err)
	}

	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 64<<10), 64<<20)
	if !sc.Scan() {
		if err := sc.Err(); err != nil {
			return nil, fmt.Errorf("read from Maquette: %w", err)
		}
		return nil, errors.New("the connection to Maquette closed without a reply")
	}
	var resp struct {
		Data struct {
			Result json.RawMessage `json:"result"`
			Error  string          `json:"error"`
		} `json:"data"`
	}
	if err := json.Unmarshal(sc.Bytes(), &resp); err != nil {
		return nil, fmt.Errorf("invalid reply from Maquette: %w", err)
	}
	if resp.Data.Error != "" {
		return nil, errors.New(resp.Data.Error)
	}
	return resultContent(resp.Data.Result), nil
}

// resultContent turns a tool result into MCP content: image results (see
// ImageResult) become image content with their details as text, text results
// (read_skill) plain text, and everything else its JSON.
func resultContent(result json.RawMessage) []mcp.Content {
	var image ImageResult
	if json.Unmarshal(result, &image) == nil && image.Type == "image" {
		content := []mcp.Content{&mcp.ImageContent{Data: image.Data, MIMEType: image.MimeType}}
		if info, err := json.Marshal(image.Info); err == nil && len(image.Info) > 0 {
			content = append(content, &mcp.TextContent{Text: string(info)})
		}
		return content
	}
	var text string
	if json.Unmarshal(result, &text) == nil {
		return []mcp.Content{&mcp.TextContent{Text: text}}
	}
	return []mcp.Content{&mcp.TextContent{Text: string(result)}}
}
