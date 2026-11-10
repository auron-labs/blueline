package editor

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"penpoc/internal/pen"
)

// shortSockPath keeps unix socket paths under the OS length limit.
func shortSockPath(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "pp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return filepath.Join(dir, "s.sock")
}

// connectMCP runs the MCP server for sock over in-memory pipes and
// returns a real client session.
func connectMCP(t *testing.T, sock string) *mcp.ClientSession {
	t.Helper()
	server, err := newMCPServer(sock)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	serverT, clientT := mcp.NewInMemoryTransports()
	go server.Run(ctx, serverT)
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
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
	pen.TextMeasure = pen.EstimateMeasurer{}
	s := newSession(parseFixture(t, "romlin.pen"))
	s.refresh()
	h := &toolHost{sessions: map[string]*session{"/p/a.pen": s}}
	sock := shortSockPath(t)
	ln, err := serveToolSocket(h, sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	cs := connectMCP(t, sock)

	if info := cs.InitializeResult().ServerInfo; info.Name != "penpoc" {
		t.Fatalf("server name %q", info.Name)
	}

	// The four pen.dev tools keep the pinned input schemas and annotations.
	listed, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]*mcp.Tool{}
	for _, tool := range listed.Tools {
		got[tool.Name] = tool
	}
	pinned, err := os.ReadFile("../../reference/mcp-tools-list.json")
	if err != nil {
		t.Fatal(err)
	}
	var found int
	for _, line := range strings.Split(string(pinned), "\n") {
		var msg struct {
			Result struct {
				Tools []mcp.Tool `json:"tools"`
			} `json:"result"`
		}
		if json.Unmarshal([]byte(line), &msg) != nil {
			continue
		}
		for _, want := range msg.Result.Tools {
			tool := got[want.Name]
			if tool == nil {
				t.Fatalf("tool %s not advertised", want.Name)
			}
			if jsonOf(t, withoutPenpocAdditions(t, want.Name, tool.InputSchema)) != jsonOf(t, want.InputSchema) || jsonOf(t, tool.Annotations) != jsonOf(t, want.Annotations) {
				t.Errorf("%s differs from the pinned contract:\n got %s %s\nwant %s %s", want.Name,
					jsonOf(t, tool.InputSchema), jsonOf(t, tool.Annotations), jsonOf(t, want.InputSchema), jsonOf(t, want.Annotations))
			}
			found++
		}
	}
	if found != 4 {
		t.Fatalf("compared %d pinned tools, want 4", found)
	}
	if got["save"] == nil {
		t.Fatal("save not advertised")
	}
	assertBrowserToolActionsArePinned(t, got["browser"])

	state := callTool(t, cs, "get_app_state", nil)
	if state.IsError || !strings.Contains(resultText(t, state), `"filePath":"/p/a.pen"`) {
		t.Fatalf("get_app_state: %+v", state)
	}

	before := s.doc.NodeCount()
	edit := callTool(t, cs, "execute", map[string]any{"filePath": "/p/a.pen", "input": "doc.create('rectangle',{x:1,y:2,width:5,height:6})"})
	if edit.IsError || s.doc.NodeCount() != before+1 {
		t.Fatalf("execute: %q, nodes %d -> %d", resultText(t, edit), before, s.doc.NodeCount())
	}

	// A host error is a tool error that keeps the host's message.
	bad := callTool(t, cs, "execute", map[string]any{"filePath": "/nope.pen", "input": "1"})
	if !bad.IsError || !strings.Contains(resultText(t, bad), "document not open: /nope.pen") {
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
	res := callTool(t, cs, "execute", map[string]any{"filePath": "/p/a.pen", "input": "1"})
	if !res.IsError || !strings.Contains(resultText(t, res), "Penpoc is not running") {
		t.Fatalf("want app-not-running tool error, got %+v", res)
	}
}

func TestMCPSaveWritesFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a.pen")
	if err := os.WriteFile(file, []byte(`{"version":"2.22","children":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	h, err := headlessToolHost(file)
	if err != nil {
		t.Fatal(err)
	}
	sock := shortSockPath(t)
	ln, err := serveToolSocket(h, sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	cs := connectMCP(t, sock)

	if res := callTool(t, cs, "execute", map[string]any{"filePath": file, "input": "doc.create('rectangle',{id:'r1',x:0,y:0,width:10,height:10})"}); res.IsError {
		t.Fatal(resultText(t, res))
	}
	if disk, _ := loadDocFile(file); disk.NodeCount() != 0 {
		t.Fatal("execute wrote the file before save")
	}
	if res := callTool(t, cs, "save", map[string]any{"filePath": file}); res.IsError {
		t.Fatal(resultText(t, res))
	}
	disk, err := loadDocFile(file)
	if err != nil || disk.NodeCount() != 1 {
		t.Fatalf("saved file has %v nodes (err %v), want 1", disk.NodeCount(), err)
	}
	if h.sessions[file].ws.Dirty {
		t.Fatal("session still dirty after save")
	}

	if res := callTool(t, cs, "save", map[string]any{"filePath": "/missing.pen"}); !res.IsError {
		t.Fatal("saving an unopened document succeeded")
	}
}
