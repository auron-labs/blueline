package tools

import (
	"context"
	"encoding/json"
	"maquette/internal/session"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// shortSockPath keeps unix socket paths under the OS length limit.
func shortSockPath(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "pp") //nolint:usetesting // t.TempDir paths include the test name and can pass the socket path limit
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	return filepath.Join(dir, "s.sock")
}

// connectMCP runs the MCP server for sock over in-memory pipes and
// returns a real client session.
func connectMCP(t *testing.T, sock string) *mcp.ClientSession {
	t.Helper()
	return connectMCPIn(t, sock, "")
}

// connectMCPIn is connectMCP for the server started for the project at projectRoot.
func connectMCPIn(t *testing.T, sock, projectRoot string) *mcp.ClientSession {
	t.Helper()
	server, err := newMCPServer(sock, projectRoot)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	serverT, clientT := mcp.NewInMemoryTransports()
	go func() { _ = server.Run(ctx, serverT) }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, clientT, nil)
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

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestMCPServerAgainstToolHost(t *testing.T) {
	s := session.New(parseFixture(t, "romlin.mqt"))
	h := newTestHost(map[string]*session.Session{"/p/a.mqt": s})
	sock := shortSockPath(t)
	ln, err := ServeSocket(h, sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := ln.Close(); err != nil {
			t.Error(err)
		}
	})
	cs := connectMCP(t, sock)

	if info := cs.InitializeResult().ServerInfo; info.Name != "maquette" {
		t.Fatalf("server name %q", info.Name)
	}

	listed, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]*mcp.Tool{}
	for _, tool := range listed.Tools {
		if got[tool.Name] != nil {
			t.Errorf("tool %s is advertised twice", tool.Name)
		}
		got[tool.Name] = tool
	}
	for _, name := range []string{"execute", "get_app_state", "get_style", "read_skill"} {
		if got[name] == nil {
			t.Fatalf("%s not advertised", name)
		}
	}
	if got["save"] == nil {
		t.Fatal("save not advertised")
	}
	assertBrowserToolSchema(t, got["browser"])

	state := callTool(t, cs, "get_app_state", nil)
	if state.IsError || !strings.Contains(resultText(t, state), `"filePath":"/p/a.mqt"`) {
		t.Fatalf("get_app_state: %+v", state)
	}

	before := s.Doc.NodeCount()
	edit := callTool(t, cs, "execute", map[string]any{"filePath": "/p/a.mqt", "input": "doc.create('rectangle',{x:1,y:2,width:5,height:6})"})
	if edit.IsError || s.Doc.NodeCount() != before+1 {
		t.Fatalf("execute: %q, nodes %d -> %d", resultText(t, edit), before, s.Doc.NodeCount())
	}

	// A host error is a tool error that keeps the host's message.
	bad := callTool(t, cs, "execute", map[string]any{"filePath": "/nope.mqt", "input": "1"})
	if !bad.IsError || !strings.Contains(resultText(t, bad), "document not open: /nope.mqt") {
		t.Fatalf("host error not surfaced: %+v", bad)
	}

	skill := callTool(t, cs, "read_skill", map[string]any{"path": "execute.md"})
	want, _ := skillFiles.ReadFile("skills/execute.md")
	if skill.IsError || resultText(t, skill) != string(want) {
		t.Fatalf("read_skill {path} did not return execute.md: %.80q", resultText(t, skill))
	}
}

func TestMCPToolCallWithoutApp(t *testing.T) {
	cs := connectMCP(t, shortSockPath(t))
	// Handshake and discovery work with the app closed.
	if listed, err := cs.ListTools(context.Background(), nil); err != nil || len(listed.Tools) == 0 {
		t.Fatalf("tools/list without app: %v", err)
	}
	res := callTool(t, cs, "execute", map[string]any{"filePath": "/p/a.mqt", "input": "1"})
	if !res.IsError || !strings.Contains(resultText(t, res), "Maquette is not running") {
		t.Fatalf("want app-not-running tool error, got %+v", res)
	}
}

func TestMCPSaveWritesFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a.mqt")
	if err := os.WriteFile(file, []byte(`{"version":"1","children":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	h := NewHeadlessHost(nil, RefuseToAsk)
	if _, err := h.OpenHeadless(file); err != nil {
		t.Fatal(err)
	}
	sock := shortSockPath(t)
	ln, err := ServeSocket(h, sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := ln.Close(); err != nil {
			t.Error(err)
		}
	})
	cs := connectMCP(t, sock)

	if res := callTool(t, cs, "execute", map[string]any{"filePath": file, "input": "doc.create('rectangle',{id:'r1',x:0,y:0,width:10,height:10})"}); res.IsError {
		t.Fatal(resultText(t, res))
	}
	if disk, _ := LoadDesign(file); disk.NodeCount() != 0 {
		t.Fatal("execute wrote the file before save")
	}
	if res := callTool(t, cs, "save", map[string]any{"filePath": file}); res.IsError {
		t.Fatal(resultText(t, res))
	}
	disk, err := LoadDesign(file)
	if err != nil || disk.NodeCount() != 1 {
		t.Fatalf("saved file has %v nodes (err %v), want 1", disk.NodeCount(), err)
	}
	if h.sessions[file].WS.Dirty {
		t.Fatal("session still dirty after save")
	}

	if res := callTool(t, cs, "save", map[string]any{"filePath": "/missing.mqt"}); !res.IsError {
		t.Fatal("saving an unopened document succeeded")
	}
}

// Hosts render a tool's _meta.ui.resourceUri as an MCP App, so every URI a
// tool names must read back as an app document, even with Maquette closed.
func TestMCPAppResourcesResolve(t *testing.T) {
	cs := connectMCP(t, shortSockPath(t))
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
