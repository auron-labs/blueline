package mcpserver

import (
	"blueline/internal/daemon"
	"blueline/internal/daemon/server"
	"blueline/internal/designfile"
	"blueline/internal/docpath"
	"blueline/internal/gitrepo"
	"blueline/internal/implementation"
	"blueline/internal/projects"
	"blueline/internal/testsupport/testhome"
	"blueline/internal/toolbus"
	"blueline/internal/toolhost"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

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

func TestMain(m *testing.M) {
	// A test binary that re-executed itself here would run the whole suite
	// again, so the default spawn fails; tests that need a daemon run one in
	// this process.
	daemon.Spawn = func() error { return errors.New("unexpected daemon spawn") }
	remove := testhome.Set()
	code := m.Run()
	remove()
	os.Exit(code)
}

// setSpawn replaces the daemon spawn for the test.
func setSpawn(t *testing.T, spawn func() error) {
	t.Helper()
	previous := daemon.Spawn
	daemon.Spawn = spawn
	t.Cleanup(func() { daemon.Spawn = previous })
}

// spawnInProcess makes a spawn run the daemon in this process, and returns the
// number of spawns. The daemons it started are released when the test ends.
func spawnInProcess(t *testing.T) *atomic.Int32 {
	t.Helper()
	var spawned atomic.Int32
	var running sync.WaitGroup
	setSpawn(t, func() error {
		spawned.Add(1)
		running.Go(func() { _ = server.Run("127.0.0.1:0") })
		return nil
	})
	t.Cleanup(func() {
		releaseDaemon(t)
		running.Wait()
	})
	return &spawned
}

// releaseDaemon asks a daemon that owns the shared socket to leave, and waits
// until the lock is free.
func releaseDaemon(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := daemon.Stop(ctx); err != nil {
		if _, ok := errors.AsType[*toolbus.DialError](err); !ok {
			t.Errorf("release the daemon: %v", err)
		}
	}
}

// newProject makes a project folder holding one empty design and returns the
// folder and the design's path.
func newProject(t *testing.T, design string) (root, path string) {
	t.Helper()
	root = shortDir(t)
	path = filepath.Join(root, docpath.DesignDirName, design)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"version":"1","children":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, path
}

// isolate points the shared socket lookup at an empty home folder and clears
// the agent environment, so who owns the tool host is the test's choice.
func isolate(t *testing.T) (home string) {
	t.Helper()
	home = shortDir(t)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv(toolhost.ToolSocketEnv, "")
	t.Setenv(toolhost.AgentTurnEnv, "")
	t.Setenv(toolhost.ProjectRootEnv, "")
	return home
}

// headlessHandler is a headless host for the project at root.
func headlessHandler(root string) toolbus.Handler {
	h := toolhost.NewHeadlessHost(&projects.Project{Name: "relay", Path: root}, toolhost.RefuseToAsk)
	return h.Serve
}

// serveApp serves a headless host for the project at root on the shared app
// socket, through the claim, as the app does.
func serveApp(t *testing.T, root string) {
	t.Helper()
	claim, err := toolbus.TryClaim(appSocket(t), headlessHandler(root), toolbus.Control{Owner: toolbus.OwnerApp})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = claim.Close() })
}

// serveHeadless serves a headless host for the project at root on the socket.
func serveHeadless(t *testing.T, root, sock string) {
	t.Helper()
	ln, err := toolbus.ServeSocket(headlessHandler(root), sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
}

// connect starts the server for the project dir over in-memory pipes, as at
// startup, and returns a real MCP client session. Without an app, calls start
// a daemon in this process.
func connect(t *testing.T, projectDir string) *mcp.ClientSession {
	t.Helper()
	return connectWith(t, projectDir, nil)
}

func connectWith(t *testing.T, projectDir string, options *mcp.ClientOptions) *mcp.ClientSession {
	t.Helper()
	spawnInProcess(t)
	r, err := newRelay(projectDir)
	if err != nil {
		t.Fatal(err)
	}
	server, err := newServer(r.call, r.root, r.headless)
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
	d, err := designfile.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return d.NodeCount()
}

// With no app running, calls start the background process, which opens
// designs on demand and writes an edit to the file when the client saves.
func TestToolCallsRelayToTheDaemonWithoutApp(t *testing.T) {
	isolate(t)
	root, design := newProject(t, "a.ble")
	cs := connect(t, root)

	if info := cs.InitializeResult().ServerInfo; info.Name != "blueline" {
		t.Fatalf("server name %q", info.Name)
	}
	if !slices.Contains(toolNames(t, cs), "execute") {
		t.Fatal("tools/list lacks execute")
	}
	if _, err := daemon.Owner(context.Background()); err == nil {
		t.Fatal("initialize and tools/list started the daemon")
	}

	list := callTool(t, cs, "list_designs", nil)
	if list.IsError || !strings.Contains(resultText(t, list), "a.ble") {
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
	if res := callTool(t, cs, "save", map[string]any{"filePath": filepath.Join(root, "missing.ble")}); !res.IsError {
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

// Each call finds the owner of the tool host: BLUELINE_TOOL_SOCKET as named,
// else the shared socket, which a call fills with a daemon when nobody owns it.
func TestBackendChoice(t *testing.T) {
	localRoot, _ := newProject(t, "local.ble")
	remoteRoot, _ := newProject(t, "remote.ble")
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
		cs := connect(t, localRoot)
		if got := designs(t, cs); !strings.Contains(got, "remote.ble") || strings.Contains(got, "local.ble") {
			t.Fatalf("designs from the named socket's host: %s", got)
		}
		if _, err := daemon.Owner(context.Background()); err == nil {
			t.Fatal("a named socket started a daemon")
		}
	})
	t.Run("named socket nobody serves", func(t *testing.T) {
		home := isolate(t)
		t.Setenv(toolhost.ToolSocketEnv, filepath.Join(home, "gone.sock"))
		cs := connect(t, localRoot)
		spawned := countSpawns(t)
		res := callTool(t, cs, "list_designs", nil)
		if !res.IsError || !strings.Contains(resultText(t, res), "Blueline is not running") {
			t.Fatalf("want the not-running error, not a fallback: %+v", res)
		}
		if spawned.Load() != 0 {
			t.Fatal("a named socket started a daemon")
		}
	})
	t.Run("running app", func(t *testing.T) {
		isolate(t)
		serveApp(t, remoteRoot)
		cs := connect(t, localRoot)
		if got := designs(t, cs); !strings.Contains(got, "remote.ble") || strings.Contains(got, "local.ble") {
			t.Fatalf("designs from the app's host: %s", got)
		}
		if !slices.Contains(toolNames(t, cs), "browser") {
			t.Fatal("the browser tool is not offered with the app running")
		}
	})
	t.Run("stale app socket", func(t *testing.T) {
		isolate(t)
		leaveStaleSocket(t, appSocket(t))
		if got := designs(t, connect(t, localRoot)); !strings.Contains(got, "local.ble") {
			t.Fatalf("designs from the daemon that replaced the stale socket: %s", got)
		}
	})
	t.Run("owner changes from daemon to app", func(t *testing.T) {
		isolate(t)
		cs := connect(t, localRoot)
		if got := designs(t, cs); !strings.Contains(got, "local.ble") {
			t.Fatalf("designs from the daemon: %s", got)
		}
		releaseDaemon(t)
		serveApp(t, remoteRoot)
		if got := designs(t, cs); !strings.Contains(got, "remote.ble") || strings.Contains(got, "local.ble") {
			t.Fatalf("second call did not reach the app: %s", got)
		}
	})
	t.Run("agent turn never starts a daemon", func(t *testing.T) {
		isolate(t)
		t.Setenv(toolhost.AgentTurnEnv, "turn-token")
		t.Setenv(toolhost.ProjectRootEnv, localRoot)
		cs := connect(t, localRoot)
		spawned := countSpawns(t)
		res := callTool(t, cs, "list_designs", nil)
		if !res.IsError || !strings.Contains(resultText(t, res), "Blueline is not running") {
			t.Fatalf("want the not-running error: %+v", res)
		}
		if spawned.Load() != 0 {
			t.Fatal("an agent turn's relay started a daemon")
		}
	})
	t.Run("agent turn sends no project root", func(t *testing.T) {
		isolate(t)
		t.Setenv(toolhost.AgentTurnEnv, "turn-token")
		t.Setenv(toolhost.ProjectRootEnv, localRoot)
		var gotRoot, gotClient atomic.Value
		serveStandIn(t, func(clientID, root string) error {
			gotClient.Store(clientID)
			gotRoot.Store(root)
			return nil
		})
		if res := callTool(t, connect(t, localRoot), "list_designs", nil); res.IsError {
			t.Fatal(resultText(t, res))
		}
		if gotRoot.Load() != "" || gotClient.Load() != "turn-token" {
			t.Fatalf("sent root %q for client %q", gotRoot.Load(), gotClient.Load())
		}
	})
	t.Run("relays have their own client ids", func(t *testing.T) {
		isolate(t)
		var ids sync.Map
		serveStandIn(t, func(clientID, root string) error {
			ids.Store(clientID, root)
			return nil
		})
		callTool(t, connect(t, localRoot), "list_designs", nil)
		if root, ok := ids.Load(clientID()); !ok || root != localRoot || !strings.HasPrefix(clientID(), "mcp-") {
			t.Fatalf("client id %q, root %v", clientID(), root)
		}
	})
	t.Run("retry is followed", func(t *testing.T) {
		isolate(t)
		var calls atomic.Int32
		serveStandIn(t, func(string, string) error {
			if calls.Add(1) == 1 {
				return toolbus.ErrRetry
			}
			return nil
		})
		cs := connect(t, localRoot)
		if res := callTool(t, cs, "list_designs", nil); res.IsError {
			t.Fatal(resultText(t, res))
		}
		if calls.Load() != 2 {
			t.Fatalf("owner saw %d requests, want the retry and one more", calls.Load())
		}
	})
}

// countSpawns replaces the spawn with one that only counts.
func countSpawns(t *testing.T) *atomic.Int32 {
	t.Helper()
	var spawned atomic.Int32
	setSpawn(t, func() error {
		spawned.Add(1)
		return nil
	})
	return &spawned
}

// serveStandIn owns the shared socket as the app, answering every call with an
// empty result unless check returns an error.
func serveStandIn(t *testing.T, check func(clientID, root string) error) {
	t.Helper()
	handler := func(clientID, root, _, _ string, _ json.RawMessage) (json.RawMessage, error) {
		if err := check(clientID, root); err != nil {
			return nil, err
		}
		return json.RawMessage(`"ok"`), nil
	}
	claim, err := toolbus.TryClaim(appSocket(t), handler, toolbus.Control{Owner: toolbus.OwnerApp})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = claim.Close() })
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
	off, _ := newProject(t, "a.ble")
	on, _ := newProject(t, "a.ble")
	if err := implementation.SetEnabled(off, false); err != nil {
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
// tool names must read back as an app document, even with Blueline closed.
func TestMCPAppResourcesResolve(t *testing.T) {
	isolate(t)
	root, _ := newProject(t, "a.ble")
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
	root, design := newProject(t, "a.ble")
	cs := connect(t, root)

	skill := callTool(t, cs, "read_skill", map[string]any{"path": "execute.md"})
	if skill.IsError || !strings.Contains(resultText(t, skill), "doc") {
		t.Fatalf("read_skill: %+v", skill)
	}
	bad := callTool(t, cs, "execute", map[string]any{"filePath": filepath.Join(root, "nope.ble"), "input": "1"})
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
	repo, _ := newProject(t, "a.ble")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(repo, "src", "ui")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sub)

	res := callTool(t, connect(t, ""), "list_designs", nil)
	if res.IsError || !strings.Contains(resultText(t, res), "a.ble") {
		t.Fatalf("list_designs: %+v", res)
	}
}

// git runs git in dir and returns what it printed.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	args = append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)
	out, err := gitrepo.Run(context.Background(), dir, nil, args...)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

// An agent in a linked worktree edits the main worktree's links, but they
// describe the code the agent has in front of it.
func TestTrackingInALinkedWorktreeReadsItsCode(t *testing.T) {
	isolate(t)
	main, design := newProject(t, "Home.ble")
	write := func(dir, name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Dir(design), "Home.ble", `{"version":"1","children":[{"type":"frame","id":"home","name":"Home","width":10,"height":10}]}`)
	write(main, "app.go", "main\n")
	write(main, ".gitignore", ".worktrees\n")
	git(t, main, "init", "-q")
	git(t, main, "add", "-A")
	git(t, main, "commit", "-qm", "main")
	linked := filepath.Join(main, ".worktrees", "task")
	git(t, main, "worktree", "add", "-q", "-b", "task", linked)
	write(linked, "app.go", "branch\n")
	write(linked, "new.go", "new\n")

	status := func(cs *mcp.ClientSession) implementation.LinkReport {
		t.Helper()
		res := callTool(t, cs, "get_implementation_status", nil)
		if res.IsError {
			t.Fatal(resultText(t, res))
		}
		var report implementation.ProjectReport
		if err := json.Unmarshal([]byte(resultText(t, res)), &report); err != nil {
			t.Fatal(err)
		}
		return report.Designs[0].Links[0]
	}

	t.Chdir(linked)
	cs := connect(t, "")
	// new.go exists only in the worktree; app.go is given by its full path.
	res := callTool(t, cs, "mark_implemented", map[string]any{
		"filePath": design, "nodeId": "home", "codePaths": []string{"new.go", filepath.Join(linked, "app.go")},
	})
	if res.IsError {
		t.Fatal(resultText(t, res))
	}
	file, err := implementation.Load(main)
	if err != nil {
		t.Fatal(err)
	}
	link, ok := file.Find("Home.ble", "home")
	if !ok || len(link.Code) != 2 || link.Code[0].Path != "new.go" || link.Code[1].Path != "app.go" {
		t.Fatalf("link in the main worktree: %+v", link)
	}
	if got := status(cs); got.Status != implementation.InSync {
		t.Fatalf("status in the worktree: %+v", got)
	}

	git(t, linked, "add", "-A")
	git(t, linked, "commit", "-qm", "branch")
	write(linked, "app.go", "branch\nmore\n")
	got := status(cs)
	if got.Status != implementation.Unverified || got.Detail == nil || len(got.Detail.Code) != 1 {
		t.Fatalf("status after an edit in the worktree: %+v", got)
	}
	want := implementation.CodeChange{Path: "app.go", Base: git(t, linked, "rev-parse", "HEAD"), Added: 1}
	if got.Detail.Code[0] != want {
		t.Fatalf("change %+v, want %+v", got.Detail.Code[0], want)
	}

	t.Run("main worktree", func(t *testing.T) {
		t.Chdir(main)
		if got := status(connect(t, "")); got.Status != implementation.Unverified || !got.Code[0].Missing {
			t.Fatalf("the unmerged code reads as present in the main worktree: %+v", got)
		}
	})
	t.Run("ignored code keeps its project path", func(t *testing.T) {
		res := callTool(t, cs, "ignore_implementation", map[string]any{"codePath": filepath.Join(linked, "new.go"), "ignored": true})
		if res.IsError {
			t.Fatal(resultText(t, res))
		}
		if file, err := implementation.Load(main); err != nil || !slices.Equal(file.Ignore.Code, []string{"new.go"}) {
			t.Fatalf("ignored %v, %v", file.Ignore.Code, err)
		}
	})
}

// Outside git, the client's user is asked which folder is the project.
func TestProjectFolderIsAskedOutsideGit(t *testing.T) {
	isolate(t)
	project, _ := newProject(t, "a.ble")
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
			if res.IsError || !strings.Contains(resultText(t, res), "a.ble") {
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

// A project with no .blueline folder has no designs, and creating one makes the
// folder at the project root, never in the subdirectory the client started in.
func TestMissingDesignFolderIsCreatedAtTheProjectRoot(t *testing.T) {
	tempRepo := func(t *testing.T) string {
		repo := shortDir(t)
		if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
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
			if _, err := os.Stat(filepath.Join(root, docpath.DesignDirName, "Landing.ble")); err != nil {
				t.Fatalf("design not written at the project root: %v", err)
			}
			if _, err := os.Stat(filepath.Join(sub, docpath.DesignDirName)); !os.IsNotExist(err) {
				t.Fatalf("a design folder was made in the starting directory: %v", err)
			}
		})
	}
}

func appSocket(t *testing.T) string {
	t.Helper()
	sock, err := toolbus.AppSocketPath()
	if err != nil {
		t.Fatal(err)
	}
	return sock
}
