// Package mcpserver is `maquette-cli mcp`: an MCP server over stdio that
// offers the Maquette tools. It runs each call in the open app when there is
// one, and in a headless tool host otherwise.
package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"maquette/internal/errreport"
	"maquette/internal/implementation"
	"maquette/internal/projects"
	"maquette/internal/toolbus"
	"maquette/internal/toolhost"
	"os"
	"path/filepath"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const instructions = `This MCP server is for interacting with the Maquette app and .mqt design files (web/mobile apps and websites). Use it to read, generate, and validate designs.

Edit .mqt files only through these MCP tools; do not read or write them directly. When the Maquette app has the project open, edits show live in the editor; otherwise they are written to the files when you call save. Follow each tool's input schema exactly.

Make sure you are aware of the .mqt schema and the instructions for the execute tool (read_skill).`

// backend runs one tool call and returns its result as JSON.
type backend func(ctx context.Context, name string, args json.RawMessage) (json.RawMessage, error)

// clientID identifies this server to the host. The in-app agent launches it
// with its turn's token, which lets the app group that turn's edits.
func clientID() string {
	if token := os.Getenv(toolhost.AgentTurnEnv); token != "" {
		return token
	}
	return "maquette-mcp"
}

// Serve serves the Maquette tools over MCP on stdio until the client
// disconnects. projectDir is the project to serve when the app is not running.
//
// The backend is chosen once, at startup. A socket named by MAQUETTE_TOOL_SOCKET
// is used as given. Otherwise the running app's socket is used if it accepts
// connections, and if not the tools run in this process on projectDir.
func Serve(projectDir string) error {
	call, root, err := chooseBackend(projectDir)
	if err != nil {
		return err
	}
	server, err := newServer(call, root)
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

// chooseBackend picks where tool calls run, and returns the project folder
// whose tools are offered: "" outside a project.
func chooseBackend(projectDir string) (backend, string, error) {
	dir, err := filepath.Abs(projectDir)
	if err != nil {
		return nil, "", fmt.Errorf("resolve %s: %w", projectDir, err)
	}
	if sock := os.Getenv(toolhost.ToolSocketEnv); sock != "" {
		return relayTo(sock), relayProjectRoot(dir), nil
	}
	if sock := toolbus.AppSocketPath(); toolbus.Reachable(sock) {
		return relayTo(sock), relayProjectRoot(dir), nil
	}
	root := implementation.FindProjectRoot(dir)
	if root == "" {
		root = dir
	}
	h := toolhost.NewHeadlessHost(&projects.Project{Name: filepath.Base(root), Path: root}, toolhost.RefuseToAsk)
	return func(_ context.Context, name string, args json.RawMessage) (json.RawMessage, error) {
		return h.Serve(clientID(), name, args)
	}, root, nil
}

func relayTo(sock string) backend {
	return func(ctx context.Context, name string, args json.RawMessage) (json.RawMessage, error) {
		return toolbus.Call(ctx, sock, clientID(), name, args)
	}
}

// relayProjectRoot is the project a relayed server was started for: the
// in-app agent's, which it names in ProjectRootEnv, else the one holding
// projectDir, as for a client started from the project's .mcp.json. It is ""
// outside a project.
func relayProjectRoot(projectDir string) string {
	if root, ok := os.LookupEnv(toolhost.ProjectRootEnv); ok {
		return root
	}
	return implementation.FindProjectRoot(projectDir)
}

// newServer advertises the bundled tool definitions and runs calls on call.
// The tracking tools are advertised only when the project at projectRoot
// tracks implementation. initialize and tools/list never run a tool, so they
// work whichever backend is chosen.
func newServer(call backend, projectRoot string) (*mcp.Server, error) {
	definitions, err := toolhost.ToolDefinitions(projectRoot != "" && implementation.Enabled(projectRoot))
	if err != nil {
		return nil, err
	}
	server := mcp.NewServer(
		&mcp.Implementation{Name: "maquette", Version: "1.0.0"},
		&mcp.ServerOptions{Instructions: instructions},
	)
	for _, definition := range definitions {
		server.AddTool(definition, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return toolResult(ctx, call, definition.Name, req.Params.Arguments), nil
		})
	}
	return server, nil
}

// toolResult runs one tool call and converts its result; failures become
// isError results so the agent sees them rather than a protocol error.
func toolResult(ctx context.Context, call backend, name string, args json.RawMessage) *mcp.CallToolResult {
	result, err := call(ctx, name, args)
	if err != nil {
		return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}}}
	}
	return &mcp.CallToolResult{Content: resultContent(result)}
}

// resultContent turns a tool result into MCP content: image results (see
// toolhost.ImageResult) become image content with their details as text, text
// results (read_skill) plain text, and everything else its JSON.
func resultContent(result json.RawMessage) []mcp.Content {
	var image toolhost.ImageResult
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
