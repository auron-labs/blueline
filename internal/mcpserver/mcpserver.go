// Package mcpserver is `blueline-cli mcp`: an MCP server over stdio that
// offers the Blueline tools. It relays each call to whichever process owns the
// tool host: the open app, or the Blueline background process, which a call
// starts when nothing runs.
package mcpserver

import (
	"blueline/internal/daemon"
	"blueline/internal/implementation"
	"blueline/internal/toolbus"
	"blueline/internal/toolhost"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const instructions = `Use these tools to design native apps, mobile apps and websites in Blueline. For design work, act as a senior product designer and art director. In order, follow the user's brief and established identity, clarify the task and content, compose the screen, choose appropriate character, and execute consistently with rendered verification. Use realistic sample content and supplied facts for product claims.

Edit .ble files only through these MCP tools; do not read or write them directly. When the Blueline app has the project open, edits show live in the editor; otherwise they are written to the files when you call save. Follow each tool's input schema exactly.

Call read_skill for the index of reference files, then read only the ones your task needs (for example read_skill {path:"execute.md"} before editing with execute), each once. Before composing a new screen or reworking one, always read craft.md and the platform file it names, however detailed the request is, then the files craft.md names for the kind of screen, the product's field and the look. For substantial composition work, use the plan and first-screen render loop in craft.md before extending the design to more screens. Fix scoped correctness issues from check_design, inspect visual quality in a screenshot, and keep stylistic choices that serve the brief, platform or identity. Before implementing a design in the project's code, or checking code against a design, read implement.md.`

// mcpAppHTML is the MCP Apps view (ui://) that hosts such as T3 Code render
// in place of the get_screenshot, check_design and list_comments calls that
// name it in their _meta.ui.resourceUri.
//
//go:embed mcp_app.html
var mcpAppHTML string

const (
	mcpAppURI      = "ui://blueline/design.html"
	mcpAppMIMEType = "text/html;profile=mcp-app"
)

// backend runs one tool call and returns its result as JSON. responses holds
// the client's answers to input requests the backend made on an earlier try of
// the same call.
type backend func(ctx context.Context, name string, args json.RawMessage, responses mcp.InputResponseMap) (json.RawMessage, error)

// processID names this server to the host when no agent turn does.
var processID = sync.OnceValue(func() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "mcp-" + hex.EncodeToString(b[:])
})

// clientID identifies this server to the host. The in-app agent launches it
// with its turn's token, which lets the app group that turn's edits; any other
// client gets an id of its own, so agents do not share helpers.
func clientID() string {
	if token := os.Getenv(toolhost.AgentTurnEnv); token != "" {
		return token
	}
	return processID()
}

// Serve serves the Blueline tools over MCP on stdio until the client
// disconnects. projectDir is the project the tools act on; "" means the one
// holding the current directory.
//
// Each call finds the tool host's owner again: the app when it is running,
// otherwise the Blueline background process, which a call starts when nothing
// runs. A socket named by BLUELINE_TOOL_SOCKET is used as given.
func Serve(projectDir string) error {
	r, err := newRelay(projectDir)
	if err != nil {
		return err
	}
	server, err := newServer(r.call, r.root, r.headless)
	if err != nil {
		return err
	}
	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		err = fmt.Errorf("serve over stdio: %w", err)
		errorreport.Capture(err, "Serve", "mcpserver")
		return err
	}
	return nil
}

// relay sends each tool call to the owner of the tool host.
type relay struct {
	sock      string // a socket named by BLUELINE_TOOL_SOCKET, else ""
	agentTurn bool   // started by the app's Agent panel: never starts anything
	dir       string // where the client was started
	// headless is true when the app did not own the host at startup, so the
	// browser tool is not offered.
	headless bool

	mu   sync.Mutex
	root string // the project folder; "" until known
}

func newRelay(projectDir string) (*relay, error) {
	explicit := projectDir != ""
	if !explicit {
		var err error
		if projectDir, err = os.Getwd(); err != nil {
			return nil, fmt.Errorf("find the current directory: %w", err)
		}
	}
	dir, err := filepath.Abs(projectDir)
	if err != nil {
		return nil, fmt.Errorf("resolve %s: %w", projectDir, err)
	}
	r := &relay{sock: os.Getenv(toolhost.ToolSocketEnv), agentTurn: os.Getenv(toolhost.AgentTurnEnv) != "", dir: dir, root: dir}
	if !explicit {
		r.root = implementation.DiscoverRoot(dir)
	}
	if r.agentTurn {
		// The in-app agent names its own project, which is "" outside one.
		r.root = os.Getenv(toolhost.ProjectRootEnv)
	}
	r.headless = r.sock == "" && !appOwnsHost()
	return r, nil
}

// appOwnsHost reports whether the running app owns the tool host.
func appOwnsHost() bool {
	st, err := daemon.Owner(context.Background())
	return err == nil && st.Owner == toolbus.OwnerApp
}

func (r *relay) call(ctx context.Context, name string, args json.RawMessage, responses mcp.InputResponseMap) (json.RawMessage, error) {
	switch {
	case r.sock != "":
		return toolbus.Call(ctx, r.sock, clientID(), "", name, args)
	case r.agentTurn:
		// A turn's token means nothing outside the app, so there is no root
		// to send and no daemon to start.
		return daemon.Call(ctx, clientID(), "", name, args, false)
	}
	root, err := r.projectRoot(ctx, responses)
	if err != nil {
		return nil, err
	}
	return daemon.Call(ctx, clientID(), root, name, args, true)
}

// projectRoot is the folder to send with a call. When the project is not known
// it is "" if the app owns the host, which acts on its own project, and
// otherwise the folder the client's user names, asked before anything starts.
func (r *relay) projectRoot(ctx context.Context, responses mcp.InputResponseMap) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.root != "" {
		return r.root, nil
	}
	if st, err := daemon.Owner(ctx); err == nil && st.Owner == toolbus.OwnerApp {
		return "", nil
	}
	chosen, err := chosenFolder(responses, r.dir)
	if err != nil {
		return "", err
	}
	r.root = chosen
	return chosen, nil
}

// projectFolderKey names the input request that asks for the project folder.
const projectFolderKey = "project_folder"

// folderNeededError is the error of a call that cannot run until the client's user
// names the project folder; dir is where the client was started.
type folderNeededError struct{ dir string }

func (a *folderNeededError) Error() string {
	return a.dir + " is not in a git repository or a Blueline project; the project folder is needed"
}

func (a *folderNeededError) inputRequest() *mcp.ElicitParams {
	return &mcp.ElicitParams{
		Message: a.dir + " is not in a git repository. Which folder is the Blueline project?",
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
		return "", fmt.Errorf("no project folder was chosen for %s; start blueline-cli mcp with --project <folder>", dir)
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
// resources/read never run a tool, so they work whoever owns the tool host.
func newServer(call backend, projectRoot string, headless bool) (*mcp.Server, error) {
	definitions, err := toolhost.ToolDefinitions(projectRoot != "" && implementation.Enabled(projectRoot), headless)
	if err != nil {
		return nil, err
	}
	server := mcp.NewServer(
		&mcp.Implementation{Name: "blueline", Version: "1.0.0"},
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
		Title:       "Blueline design",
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
		err = fmt.Errorf("%w, and the client cannot be asked for it; start blueline-cli mcp with --project <folder>", err)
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
