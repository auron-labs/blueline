package mcpserver

import (
	"context"
	"encoding/json"
	"maquette/internal/implementation"
	"maquette/internal/projects"
	"maquette/internal/toolbus"
	"maquette/internal/toolhost"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// shortDir is a temp dir with a path short enough for a unix socket.
func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "mq") //nolint:usetesting // t.TempDir paths include the test name and can pass the socket path limit
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	return dir
}

// newProject makes a project folder holding one empty design and returns the
// folder and the design's path.
func newProject(t *testing.T, design string) (root, path string) {
	t.Helper()
	root = shortDir(t)
	path = filepath.Join(root, projects.DesignDirName, design)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"version":"1","children":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, path
}

// isolate points the app socket lookup at an empty home folder and clears the
// agent environment, so the choice of backend is the test's.
func isolate(t *testing.T) (home string) {
	t.Helper()
	home = shortDir(t)
	t.Setenv("HOME", home)
	t.Setenv(toolhost.ToolSocketEnv, "")
	t.Setenv(toolhost.AgentTurnEnv, "")
	t.Setenv(toolhost.ProjectRootEnv, "")
	return home
}

// serveHeadless serves a headless host for the project at root on the socket.
func serveHeadless(t *testing.T, root, sock string) {
	t.Helper()
	h := toolhost.NewHeadlessHost(&projects.Project{Name: "relay", Path: root}, toolhost.RefuseToAsk)
	ln, err := toolbus.ServeSocket(h, sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
}

// connect starts the server for the project dir over in-memory pipes, with
// the backend chosen as at startup, and returns a real MCP client session.
func connect(t *testing.T, projectDir string) *mcp.ClientSession {
	t.Helper()
	return connectWith(t, projectDir, nil)
}

func connectWith(t *testing.T, projectDir string, options *mcp.ClientOptions) *mcp.ClientSession {
	t.Helper()
	call, root, headless, err := chooseBackend(projectDir)
	if err != nil {
		t.Fatal(err)
	}
	server, err := newServer(call, root, headless)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	serverT, clientT := mcp.NewInMemoryTransports()
	go func() { _ = server.Run(ctx, serverT) }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, options).Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := cs.Close(); err != nil {
			t.Error(err)
		}
	})
	return cs
}

func callTool(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: protocol error: %v", name, err)
	}
	return res
}

func resultText(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	if len(res.Content) != 1 {
		t.Fatalf("want one content block, got %d", len(res.Content))
	}
	return res.Content[0].(*mcp.TextContent).Text
}

func toolNames(t *testing.T, cs *mcp.ClientSession) []string {
	t.Helper()
	listed, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(listed.Tools))
	for _, tool := range listed.Tools {
		names = append(names, tool.Name)
	}
	return names
}

func nodeCount(t *testing.T, path string) int {
	t.Helper()
	d, err := toolhost.LoadDesign(path)
	if err != nil {
		t.Fatal(err)
	}
	return d.NodeCount()
}

// With no app running, the server hosts the tools itself: designs open on
// demand and an edit reaches the file when the client saves.
func TestToolCallsRunInProcessWithoutApp(t *testing.T) {
	isolate(t)
	root, design := newProject(t, "a.mqt")
	cs := connect(t, root)

	if info := cs.InitializeResult().ServerInfo; info.Name != "maquette" {
		t.Fatalf("server name %q", info.Name)
	}
	if !slices.Contains(toolNames(t, cs), "execute") {
		t.Fatal("tools/list lacks execute")
	}

	list := callTool(t, cs, "list_designs", nil)
	if list.IsError || !strings.Contains(resultText(t, list), "a.mqt") {
		t.Fatalf("list_designs: %+v", list)
	}
	edit := callTool(t, cs, "execute", map[string]any{"filePath": design, "input": "doc.create('rectangle',{id:'r1',x:0,y:0,width:10,height:10})"})
	if edit.IsError {
		t.Fatal(resultText(t, edit))
	}
	if nodeCount(t, design) != 0 {
		t.Fatal("execute wrote the file before save")
	}
	if res := callTool(t, cs, "save", map[string]any{"filePath": design}); res.IsError {
		t.Fatal(resultText(t, res))
	}
	if n := nodeCount(t, design); n != 1 {
		t.Fatalf("saved file has %d nodes, want 1", n)
	}
	if res := callTool(t, cs, "save", map[string]any{"filePath": filepath.Join(root, "missing.mqt")}); !res.IsError {
		t.Fatal("saving a design that does not exist succeeded")
	}
	if slices.Contains(toolNames(t, cs), "browser") {
		t.Fatal("the browser tool is offered without the app")
	}
	state := callTool(t, cs, "get_app_state", nil)
	if state.IsError || !strings.Contains(resultText(t, state), `"mode":"headless"`) {
		t.Fatalf("get_app_state: %s", resultText(t, state))
	}
}

// The backend is chosen once: MAQUETTE_TOOL_SOCKET, else the app's socket if
// it accepts connections, else this process.
func TestBackendChoice(t *testing.T) {
	localRoot, _ := newProject(t, "local.mqt")
	remoteRoot, _ := newProject(t, "remote.mqt")
	designs := func(t *testing.T, cs *mcp.ClientSession) string {
		t.Helper()
		res := callTool(t, cs, "list_designs", nil)
		if res.IsError {
			t.Fatal(resultText(t, res))
		}
		return resultText(t, res)
	}

	t.Run("named socket", func(t *testing.T) {
		home := isolate(t)
		sock := filepath.Join(home, "agent.sock")
		serveHeadless(t, remoteRoot, sock)
		t.Setenv(toolhost.ToolSocketEnv, sock)
		if got := designs(t, connect(t, localRoot)); !strings.Contains(got, "remote.mqt") || strings.Contains(got, "local.mqt") {
			t.Fatalf("designs from the named socket's host: %s", got)
		}
	})
	t.Run("named socket nobody serves", func(t *testing.T) {
		home := isolate(t)
		t.Setenv(toolhost.ToolSocketEnv, filepath.Join(home, "gone.sock"))
		res := callTool(t, connect(t, localRoot), "list_designs", nil)
		if !res.IsError || !strings.Contains(resultText(t, res), "Maquette is not running") {
			t.Fatalf("want the not-running error, not a fallback: %+v", res)
		}
	})
	t.Run("running app", func(t *testing.T) {
		isolate(t)
		serveHeadless(t, remoteRoot, toolbus.AppSocketPath())
		if got := designs(t, connect(t, localRoot)); !strings.Contains(got, "remote.mqt") || strings.Contains(got, "local.mqt") {
			t.Fatalf("designs from the app's host: %s", got)
		}
	})
	t.Run("stale app socket", func(t *testing.T) {
		isolate(t)
		leaveStaleSocket(t, toolbus.AppSocketPath())
		if got := designs(t, connect(t, localRoot)); !strings.Contains(got, "local.mqt") {
			t.Fatalf("designs after falling back to this process: %s", got)
		}
	})
}

// leaveStaleSocket creates a socket file that refuses connections, as an app
// that quit without cleaning up leaves behind.
func leaveStaleSocket(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", path) //nolint:noctx // test fixture
	if err != nil {
		t.Fatal(err)
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTrackingToolsOnlyForTrackingProjects(t *testing.T) {
	isolate(t)
	off, _ := newProject(t, "a.mqt")
	on, _ := newProject(t, "a.mqt")
	if err := implementation.SetEnabled(on, true); err != nil {
		t.Fatal(err)
	}
	for root, want := range map[string]bool{off: false, on: true} {
		names := toolNames(t, connect(t, root))
		if got := slices.Contains(names, "mark_implemented"); got != want {
			t.Errorf("project %s: tracking tools advertised = %v, want %v", root, got, want)
		}
		if !slices.Contains(names, "execute") {
			t.Errorf("project %s lacks the ordinary tools: %v", root, names)
		}
	}
}

// Hosts render a tool's _meta.ui.resourceUri as an MCP App, so every URI a
// tool names must read back as an app document, even with Maquette closed.
func TestMCPAppResourcesResolve(t *testing.T) {
	isolate(t)
	root, _ := newProject(t, "a.mqt")
	cs := connect(t, root)
	listed, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	withApp := 0
	for _, tool := range listed.Tools {
		ui, _ := tool.Meta["ui"].(map[string]any)
		uri, _ := ui["resourceUri"].(string)
		if uri == "" {
			continue
		}
		withApp++
		read, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: uri})
		if err != nil {
			t.Fatalf("%s: read %s: %v", tool.Name, uri, err)
		}
		if len(read.Contents) != 1 || read.Contents[0].MIMEType != "text/html;profile=mcp-app" ||
			!strings.Contains(read.Contents[0].Text, "ui/initialize") {
			t.Fatalf("%s: %s is not an MCP App document", tool.Name, uri)
		}
	}
	if withApp == 0 {
		t.Fatal("no tool names an MCP App")
	}
}

// Results and tool errors reach the client as an agent expects them.
func TestResultContent(t *testing.T) {
	isolate(t)
	root, design := newProject(t, "a.mqt")
	cs := connect(t, root)

	skill := callTool(t, cs, "read_skill", map[string]any{"path": "execute.md"})
	if skill.IsError || !strings.Contains(resultText(t, skill), "doc") {
		t.Fatalf("read_skill: %+v", skill)
	}
	bad := callTool(t, cs, "execute", map[string]any{"filePath": filepath.Join(root, "nope.mqt"), "input": "1"})
	if !bad.IsError || resultText(t, bad) == "" {
		t.Fatalf("a failing call is a tool error with the host's message: %+v", bad)
	}

	if res := callTool(t, cs, "execute", map[string]any{"filePath": design, "input": "doc.create('frame',{id:'f1',x:0,y:0,width:40,height:30,fill:'#ff0000'})"}); res.IsError {
		t.Fatal(resultText(t, res))
	}
	shot := callTool(t, cs, "get_screenshot", map[string]any{"filePath": design})
	var image *mcp.ImageContent
	for _, c := range shot.Content {
		if c, ok := c.(*mcp.ImageContent); ok {
			image = c
		}
	}
	if shot.IsError || image == nil || image.MIMEType != "image/png" || len(image.Data) == 0 {
		t.Fatalf("get_screenshot: %+v", shot)
	}
	if _, err := json.Marshal(shot); err != nil {
		t.Fatal(err)
	}
}

// Started without --project, the server serves the git repository holding the
// current directory, and the main worktree for a linked one.
func TestProjectIsTheGitRoot(t *testing.T) {
	isolate(t)
	repo, _ := newProject(t, "a.mqt")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(repo, "src", "ui")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sub)

	res := callTool(t, connect(t, ""), "list_designs", nil)
	if res.IsError || !strings.Contains(resultText(t, res), "a.mqt") {
		t.Fatalf("list_designs: %+v", res)
	}
}

// Outside git, the client's user is asked which folder is the project.
func TestProjectFolderIsAskedOutsideGit(t *testing.T) {
	isolate(t)
	project, _ := newProject(t, "a.mqt")
	elsewhere := shortDir(t)
	t.Chdir(elsewhere)

	t.Run("accepted", func(t *testing.T) {
		var asked int
		cs := connectWith(t, "", &mcp.ClientOptions{
			ElicitationHandler: func(_ context.Context, _ *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
				asked++
				return &mcp.ElicitResult{Action: "accept", Content: map[string]any{"folder": project}}, nil
			},
		})
		for range 2 {
			res := callTool(t, cs, "list_designs", nil)
			if res.IsError || !strings.Contains(resultText(t, res), "a.mqt") {
				t.Fatalf("list_designs: %s", resultText(t, res))
			}
		}
		if asked != 1 {
			t.Fatalf("asked %d times, want once", asked)
		}
	})
	t.Run("declined", func(t *testing.T) {
		cs := connectWith(t, "", &mcp.ClientOptions{
			ElicitationHandler: func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
				return &mcp.ElicitResult{Action: "decline"}, nil
			},
		})
		res := callTool(t, cs, "list_designs", nil)
		if !res.IsError || !strings.Contains(resultText(t, res), "--project") {
			t.Fatalf("want an error naming --project: %+v", res)
		}
	})
	t.Run("client cannot be asked", func(t *testing.T) {
		res := callTool(t, connect(t, ""), "list_designs", nil)
		if !res.IsError || !strings.Contains(resultText(t, res), "--project") {
			t.Fatalf("want an error naming --project: %+v", res)
		}
	})
}

// A project with no .maquette folder has no designs, and creating one makes the
// folder at the project root, never in the subdirectory the client started in.
func TestMissingDesignFolderIsCreatedAtTheProjectRoot(t *testing.T) {
	tempRepo := func(t *testing.T) string {
		repo := shortDir(t)
		if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		return repo
	}
	linkedWorktree := func(t *testing.T) (main, linked string) {
		main, linked = tempRepo(t), shortDir(t)
		gitDir := filepath.Join(main, ".git", "worktrees", "linked")
		if err := os.MkdirAll(gitDir, 0o755); err != nil {
			t.Fatal(err)
		}
		for path, content := range map[string]string{
			filepath.Join(gitDir, "commondir"): "../..\n",
			filepath.Join(linked, ".git"):      "gitdir: " + gitDir + "\n",
		} {
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return main, linked
	}
	cases := map[string]func(t *testing.T) (root, start string){
		"nested directory": func(t *testing.T) (string, string) {
			repo := tempRepo(t)
			return repo, filepath.Join(repo, "src", "ui")
		},
		"linked worktree": func(t *testing.T) (string, string) {
			main, linked := linkedWorktree(t)
			return main, filepath.Join(linked, "src")
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			isolate(t)
			root, sub := setup(t)
			if err := os.MkdirAll(sub, 0o755); err != nil {
				t.Fatal(err)
			}
			t.Chdir(sub)
			cs := connect(t, "")

			list := callTool(t, cs, "list_designs", nil)
			if list.IsError {
				t.Fatal(resultText(t, list))
			}
			create := callTool(t, cs, "create_design", map[string]any{"name": "Landing"})
			if create.IsError {
				t.Fatal(resultText(t, create))
			}
			if _, err := os.Stat(filepath.Join(root, projects.DesignDirName, "Landing.mqt")); err != nil {
				t.Fatalf("design not written at the project root: %v", err)
			}
			if _, err := os.Stat(filepath.Join(sub, projects.DesignDirName)); !os.IsNotExist(err) {
				t.Fatalf("a design folder was made in the starting directory: %v", err)
			}
		})
	}
}
