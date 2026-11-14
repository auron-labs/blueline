// Package mcpserver is `maquette-cli mcp`: an MCP server over stdio that
// offers the Maquette tools. It runs each call in the open app when there is
// one, and in a headless tool host otherwise.
package mcpserver

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"maquette/internal/errreport"
	"maquette/internal/implementation"
	"maquette/internal/projects"
	"maquette/internal/toolbus"
	"maquette/internal/toolhost"
	"os"
	"path/filepath"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const instructions = `This MCP server is for interacting with the Maquette app and .mqt design files (web/mobile apps and websites). Use it to read, generate, and validate designs.

Edit .mqt files only through these MCP tools; do not read or write them directly. When the Maquette app has the project open, edits show live in the editor; otherwise they are written to the files when you call save. Follow each tool's input schema exactly.

Make sure you are aware of the .mqt schema and the instructions for the execute tool (read_skill).`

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

// backend runs one tool call and returns its result as JSON. responses holds
// the client's answers to input requests the backend made on an earlier try of
// the same call.
type backend func(ctx context.Context, name string, args json.RawMessage, responses mcp.InputResponseMap) (json.RawMessage, error)

// clientID identifies this server to the host. The in-app agent launches it
// with its turn's token, which lets the app group that turn's edits.
func clientID() string {
	if token := os.Getenv(toolhost.AgentTurnEnv); token != "" {
		return token
	}
	return "maquette-mcp"
}

// Serve serves the Maquette tools over MCP on stdio until the client
// disconnects. projectDir is the project to serve when the app is not running;
// "" means the one holding the current directory.
//
// The backend is chosen once, at startup. A socket named by MAQUETTE_TOOL_SOCKET
// is used as given. Otherwise the running app's socket is used if it accepts
// connections, and if not the tools run in this process on the project.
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
// whose tools are offered: "" when it is not known yet.
func chooseBackend(projectDir string) (backend, string, error) {
	explicit := projectDir != ""
	if !explicit {
		var err error
		if projectDir, err = os.Getwd(); err != nil {
			return nil, "", fmt.Errorf("find the current directory: %w", err)
		}
	}
	dir, err := filepath.Abs(projectDir)
	if err != nil {
		return nil, "", fmt.Errorf("resolve %s: %w", projectDir, err)
	}
	root := dir
	if !explicit {
		root = discoverRoot(dir)
	}
	if sock := os.Getenv(toolhost.ToolSocketEnv); sock != "" {
		return relayTo(sock), relayProjectRoot(root), nil
	}
	if sock := toolbus.AppSocketPath(); toolbus.Reachable(sock) {
		return relayTo(sock), relayProjectRoot(root), nil
	}
	return headlessBackend(root, dir), root, nil
}

// discoverRoot is the project folder for a client started in dir: the git
// repository holding it (the main worktree's folder for a linked worktree),
// else the nearest folder with a .maquette folder. It is "" when neither
// exists.
func discoverRoot(dir string) string {
	if root := projects.GitRoot(dir); root != "" {
		return root
	}
	return implementation.FindProjectRoot(dir)
}

func relayTo(sock string) backend {
	return func(ctx context.Context, name string, args json.RawMessage, _ mcp.InputResponseMap) (json.RawMessage, error) {
		return toolbus.Call(ctx, sock, clientID(), name, args)
	}
}

// relayProjectRoot is the project a relayed server was started for: the
// in-app agent's, which it names in ProjectRootEnv, else root, as for a client
// started from the project's .mcp.json. It is "" outside a project.
func relayProjectRoot(root string) string {
	if env, ok := os.LookupEnv(toolhost.ProjectRootEnv); ok {
		return env
	}
	return root
}

// headlessBackend runs the tools in this process on the project at root. When
// root is "" the project is not known: calls ask the client's user for the
// folder, starting from dir, until one is answered, and then use the answer.
func headlessBackend(root, dir string) backend {
	var mu sync.Mutex
	var host *toolhost.Host
	newHost := func(root string) *toolhost.Host {
		return toolhost.NewHeadlessHost(&projects.Project{Name: filepath.Base(root), Path: root}, toolhost.RefuseToAsk)
	}
	if root != "" {
		host = newHost(root)
	}
	return func(_ context.Context, name string, args json.RawMessage, responses mcp.InputResponseMap) (json.RawMessage, error) {
		mu.Lock()
		if host == nil {
			chosen, err := chosenFolder(responses, dir)
			if err != nil {
				mu.Unlock()
				return nil, err
			}
			host = newHost(chosen)
		}
		h := host
		mu.Unlock()
		return h.Serve(clientID(), name, args)
	}
}

// projectFolderKey names the input request that asks for the project folder.
const projectFolderKey = "project_folder"

// folderNeededError is the error of a call that cannot run until the client's user
// names the project folder; dir is where the client was started.
type folderNeededError struct{ dir string }

func (a *folderNeededError) Error() string {
	return a.dir + " is not in a git repository or a Maquette project; the project folder is needed"
}

func (a *folderNeededError) inputRequest() *mcp.ElicitParams {
	return &mcp.ElicitParams{
		Message: a.dir + " is not in a git repository. Which folder is the Maquette project?",
		RequestedSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"folder": map[string]any{"type": "string", "title": "Project folder", "default": a.dir},
			},
			"required": []string{"folder"},
		},
	}
}

// chosenFolder is the project folder the client's user named in responses, or
// an *folderNeededError when they have not been asked yet.
func chosenFolder(responses mcp.InputResponseMap, dir string) (string, error) {
	answer, ok := responses[projectFolderKey].(*mcp.ElicitResult)
	if !ok {
		return "", &folderNeededError{dir}
	}
	if answer.Action != "accept" {
		return "", fmt.Errorf("no project folder was chosen for %s; start maquette-cli mcp with --project <folder>", dir)
	}
	chosen, _ := answer.Content["folder"].(string)
	folder, err := filepath.Abs(chosen)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", chosen, err)
	}
	if fi, err := os.Stat(folder); err != nil || !fi.IsDir() {
		return "", fmt.Errorf("%s is not a folder", folder)
	}
	return folder, nil
}

// newServer advertises the bundled tool definitions and the MCP App view, and
// runs calls on call. The tracking tools are advertised only when the project
// at projectRoot tracks implementation. initialize, tools/list and
// resources/read never run a tool, so they work whichever backend is chosen.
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
			return toolResult(ctx, call, req, definition.Name), nil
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

// toolResult runs one tool call and converts its result; failures become
// isError results so the agent sees them rather than a protocol error.
func toolResult(ctx context.Context, call backend, req *mcp.CallToolRequest, name string) *mcp.CallToolResult {
	result, err := call(ctx, name, req.Params.Arguments, req.Params.InputResponses)
	var ask *folderNeededError
	if errors.As(err, &ask) {
		if caps := req.Session.InitializeParams().Capabilities; caps != nil && caps.Elicitation != nil {
			return &mcp.CallToolResult{InputRequests: mcp.InputRequestMap{projectFolderKey: ask.inputRequest()}}
		}
		err = fmt.Errorf("%w, and the client cannot be asked for it; start maquette-cli mcp with --project <folder>", err)
	}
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
