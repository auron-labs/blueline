package webapp

import (
	"blueline/internal/agent"
	"blueline/internal/appdata"
	"blueline/internal/docpath"
	"blueline/internal/projectlock"
	"blueline/internal/toolhost"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type yields struct {
	mu    sync.Mutex
	roots []string
}

func (y *yields) Yield(root string) error {
	y.mu.Lock()
	defer y.mu.Unlock()
	y.roots = append(y.roots, root)
	return nil
}

type testServer struct {
	*Server
	http    *httptest.Server
	project string
	tools   *yields
}

// newTestServer serves a home folder with one registered project. The
// editor's WebAssembly is not needed for the API.
func newTestServer(t *testing.T) *testServer {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	project := filepath.Join(home, "project")
	if err := os.MkdirAll(filepath.Join(project, ".blueline"), 0o755); err != nil {
		t.Fatal(err)
	}
	// The server compares canonical paths; macOS temp folders sit behind a link.
	project = docpath.Canonical(project)
	config, err := appdata.Dir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(config, 0o755); err != nil {
		t.Fatal(err)
	}
	list, _ := json.Marshal([]map[string]string{{"name": "Project", "path": project}})
	if err := os.WriteFile(filepath.Join(config, "projects.json"), list, 0o600); err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	roots, err := newFileRoots(tmp)
	if err != nil {
		t.Fatal(err)
	}
	tools := &yields{}
	s := &Server{where: "http://test", files: roots, env: map[string]string{}, app: &assets{}, tools: tools, sessions: map[string]*session{}, held: map[string]*session{}, permits: map[string]chan agent.Decision{}, turnTabs: map[string]*session{}}
	hs := httptest.NewServer(s.Handler())
	t.Cleanup(hs.Close)
	return &testServer{Server: s, http: hs, project: project, tools: tools}
}

func (ts *testServer) openSession(t *testing.T) string {
	t.Helper()
	resp, err := http.Post(ts.http.URL+"/api/session", "", nil) //nolint:noctx // a test request
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out.ID
}

// call posts a request as client.js does and returns the result and bytes.
func (ts *testServer) call(t *testing.T, session, path string, args any, body []byte) (map[string]any, []byte, int) {
	t.Helper()
	raw, _ := json.Marshal(args)
	req, _ := http.NewRequest(http.MethodPost, ts.http.URL+"/"+path, bytes.NewReader(body)) //nolint:noctx // a test request
	req.Header.Set("X-Blueline-Session", session)
	req.Header.Set("X-Blueline-Args", url.QueryEscape(string(raw)))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return nil, nil, resp.StatusCode
	}
	n := binary.BigEndian.Uint32(data)
	var result map[string]any
	if err := json.Unmarshal(data[4:4+n], &result); err != nil {
		t.Fatal(err)
	}
	return result, data[4+n:], resp.StatusCode
}

func TestFilesRoundTripInsideProjects(t *testing.T) {
	ts := newTestServer(t)
	id := ts.openSession(t)
	design := filepath.Join(ts.project, ".blueline", "home.ble")

	if res, _, _ := ts.call(t, id, "api/fs/open", map[string]any{"path": design, "flags": 0}, nil); res["error"] != "ENOENT" {
		t.Fatalf("open a missing file = %v, want ENOENT", res)
	}
	if res, _, _ := ts.call(t, id, "api/fs/open", map[string]any{"path": design, "flags": jsWRONLY | jsCREAT | jsEXCL, "mode": 0o644}, nil); res["error"] != nil {
		t.Fatalf("create = %v", res)
	}
	if res, _, _ := ts.call(t, id, "api/fs/write", map[string]any{"path": design, "mode": 0o644}, []byte(`{"version":"1"}`)); res["error"] != nil {
		t.Fatalf("write = %v", res)
	}
	res, data, _ := ts.call(t, id, "api/fs/open", map[string]any{"path": design, "flags": 0}, nil)
	if res["error"] != nil || string(data) != `{"version":"1"}` {
		t.Fatalf("open after write = %v %q", res, data)
	}
	if res, data, _ := ts.call(t, id, "api/fs/open", map[string]any{"path": design, "flags": jsWRONLY | jsTRUNC}, nil); res["error"] != nil || len(data) != 0 {
		t.Fatalf("open to truncate = %v %q, want no contents", res, data)
	}
	if res, _, _ := ts.call(t, id, "api/fs/readdir", map[string]any{"path": filepath.Dir(design)}, nil); !strings.Contains(strings.Join(toStrings(res["names"]), ","), "home.ble") {
		t.Errorf("readdir = %v", res)
	}
}

func TestFilesOutsideTheRootsAreRefused(t *testing.T) {
	ts := newTestServer(t)
	id := ts.openSession(t)
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if res, data, _ := ts.call(t, id, "api/fs/open", map[string]any{"path": outside}, nil); res["error"] != "EACCES" || len(data) != 0 {
		t.Errorf("open outside = %v %q, want EACCES", res, data)
	}
	if res, _, _ := ts.call(t, id, "api/fs/write", map[string]any{"path": outside}, []byte("x")); res["error"] != "EACCES" {
		t.Errorf("write outside = %v, want EACCES", res)
	}
	link := filepath.Join(ts.project, "escape")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if res, _, _ := ts.call(t, id, "api/fs/open", map[string]any{"path": link}, nil); res["error"] != "EACCES" {
		t.Errorf("open through a link out of the project = %v, want EACCES", res)
	}
	// Go stats each folder on the way to a path to resolve its links.
	if res, _, _ := ts.call(t, id, "api/fs/lstat", map[string]any{"path": filepath.Dir(ts.project)}, nil); res["error"] != nil {
		t.Errorf("lstat of a folder leading to a project = %v", res)
	}
	if res, _, _ := ts.call(t, id, "api/fs/readdir", map[string]any{"path": filepath.Dir(ts.project)}, nil); res["error"] != "EACCES" {
		t.Errorf("readdir of a folder leading to a project = %v, want EACCES", res)
	}
}

func TestDesignsAreWrittenInPlaceNotThroughMygosSibling(t *testing.T) {
	ts := newTestServer(t)
	id := ts.openSession(t)
	design := filepath.Join(ts.project, ".blueline", "home.ble")
	if err := os.WriteFile(design, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	sibling := filepath.Join(ts.project, ".blueline", ".home.ble.ABCD2345.tmp")
	if res, _, _ := ts.call(t, id, "api/fs/open", map[string]any{"path": sibling, "flags": jsWRONLY | jsCREAT | jsEXCL, "mode": 0o644}, nil); res["error"] != "EACCES" {
		t.Errorf("create mygo's sibling = %v, want EACCES", res)
	}
	if _, err := os.Stat(sibling); !os.IsNotExist(err) {
		t.Errorf("the sibling exists: %v", err)
	}
}

func TestEndedSessionsAreGone(t *testing.T) {
	ts := newTestServer(t)
	if _, _, status := ts.call(t, "nope", "api/fs/stat", map[string]any{"path": ts.project}, nil); status != http.StatusGone {
		t.Errorf("unknown session = %d, want 410", status)
	}
	// A cached 410 would end the next tab's session before it starts.
	req, _ := http.NewRequest(http.MethodGet, ts.http.URL+"/api/calls", nil) //nolint:noctx // a test request
	req.Header.Set("X-Blueline-Session", "nope")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusGone || resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("unknown session's poll = %d, Cache-Control %q; want 410, no-store", resp.StatusCode, resp.Header.Get("Cache-Control"))
	}
}

func TestATabHoldsItsProjectAndRunsItsToolCalls(t *testing.T) {
	ts := newTestServer(t)
	a, b := ts.openSession(t), ts.openSession(t)

	if res, _, _ := ts.call(t, a, "api/lock", map[string]any{"root": ts.project}, nil); res["error"] != "" {
		t.Fatalf("lock = %v", res)
	}
	if len(ts.tools.roots) != 1 {
		t.Errorf("the tool host was asked to yield %v, want the project once", ts.tools.roots)
	}
	if res, _, _ := ts.call(t, b, "api/lock", map[string]any{"root": ts.project}, nil); !strings.Contains(res["error"].(string), "open in Blueline in a browser at http://test") {
		t.Fatalf("second tab's lock = %v, want it refused", res)
	}
	if _, err := projectlock.Acquire(ts.project, projectlock.Holder{Kind: projectlock.KindDesktop}); !projectlock.IsHeld(err) {
		t.Fatalf("the app's lock = %v, want it refused", err)
	}
	if res, _, _ := ts.call(t, a, "api/lock", map[string]any{"root": t.TempDir()}, nil); !strings.Contains(res["error"].(string), "not one of your Blueline projects") {
		t.Errorf("lock outside the projects = %v", res)
	}

	route := ts.Route(ts.project)
	if route == nil {
		t.Fatal("no route for the held project")
	}
	type reply struct {
		out json.RawMessage
		err error
	}
	done := make(chan reply, 1)
	go func() {
		out, err := route("agent", ts.project, "", "list_designs", json.RawMessage(`{"x":1}`))
		done <- reply{out, err}
	}()
	req, _ := http.NewRequest(http.MethodGet, ts.http.URL+"/api/calls", nil) //nolint:noctx // a test request
	req.Header.Set("X-Blueline-Session", a)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&c); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if c.Name != "list_designs" {
		t.Fatalf("relayed call = %+v", c)
	}
	raw, _ := json.Marshal(map[string]int64{"id": c.ID})
	req, _ = http.NewRequest(http.MethodPost, ts.http.URL+"/api/calls/result", strings.NewReader(`{"result":{"designs":[]}}`)) //nolint:noctx // a test request
	req.Header.Set("X-Blueline-Session", a)
	req.Header.Set("X-Blueline-Args", url.QueryEscape(string(raw)))
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	select {
	case r := <-done:
		if r.err != nil || string(r.out) != `{"designs":[]}` {
			t.Errorf("relayed result = %s, %v", r.out, r.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the relayed call never finished")
	}

	if _, _, status := ts.call(t, a, "api/session/close?id="+a, nil, nil); status != http.StatusNoContent {
		t.Fatalf("close = %d", status)
	}
	if ts.Route(ts.project) != nil {
		t.Error("a closed tab still routes the project")
	}
	if res, _, _ := ts.call(t, b, "api/lock", map[string]any{"root": ts.project}, nil); res["error"] != "" {
		t.Errorf("lock after the first tab closed = %v", res)
	}
}

// fakeCodexEnv makes this test binary play a Codex that reports a thread,
// says one thing and answers.
const fakeCodexEnv = "BLUELINE_TEST_FAKE_CODEX"

func TestMain(m *testing.M) {
	if os.Getenv(fakeCodexEnv) != "" {
		runFakeCodex(os.Args[1:])
		return
	}
	os.Exit(m.Run())
}

func runFakeCodex(args []string) {
	fmt.Println(`{"type":"thread.started","thread_id":"thread-1"}`)
	fmt.Println(`{"type":"item.completed","item":{"id":"m1","type":"agent_message","text":"Working on it"}}`)
	if i := slices.Index(args, "--output-last-message"); i >= 0 && i+1 < len(args) {
		_ = os.WriteFile(args[i+1], []byte("All done"), 0o600) //nolint:gosec // G703: the path the agent runner chose
	}
}

func TestATabsAgentTurnRunsOnTheServer(t *testing.T) {
	ts := newTestServer(t)
	bin := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	codex := "codex"
	if runtime.GOOS == "windows" {
		codex += ".exe"
	}
	if err := os.WriteFile(filepath.Join(bin, codex), exe, 0o700); err != nil { //nolint:gosec // G306: the fake agent must be executable
		t.Fatal(err)
	}
	t.Setenv(fakeCodexEnv, "1")
	t.Setenv("PATH", bin)
	t.Setenv(toolhost.CLIEnv, filepath.Join(bin, "blueline-cli"))
	id := ts.openSession(t)
	turn := func() (*http.Response, error) {
		body, _ := json.Marshal(map[string]any{"provider": "Codex · CLI", "request": agent.Request{
			Prompt: "Add a page", Dir: ts.project, Conversation: "c1",
			Tools: agent.ToolServer{Env: map[string]string{toolhost.ProjectRootEnv: ts.project, toolhost.AgentTurnEnv: "token"}},
		}})
		req, _ := http.NewRequest(http.MethodPost, ts.http.URL+"/api/agent/turn", bytes.NewReader(body)) //nolint:noctx // a test request
		req.Header.Set("X-Blueline-Session", id)
		return http.DefaultClient.Do(req)
	}

	resp, err := turn()
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("a turn on a project the tab does not hold = %d, want 403", resp.StatusCode)
	}

	if res, _, _ := ts.call(t, id, "api/lock", map[string]any{"root": ts.project}, nil); res["error"] != "" {
		t.Fatalf("lock = %v", res)
	}
	resp, err = turn()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var got []turnMessage
	lines := json.NewDecoder(resp.Body)
	for {
		var m turnMessage
		if err := lines.Decode(&m); err == io.EOF { //nolint:musttag // agent.Event's field names are the wire format
			break
		} else if err != nil {
			t.Fatal(err)
		}
		got = append(got, m)
	}
	if len(got) != 3 || got[0].Event == nil || got[0].Event.Text != "Working on it" || got[1].Session != "thread-1" || !got[2].Done || got[2].Reply != "All done" || got[2].Error != "" {
		raw, _ := json.Marshal(got) //nolint:musttag // agent.Event's field names are the wire format
		t.Errorf("turn stream = %s", raw)
	}

	// The agent's MCP server sends no project with a turn's calls; its token
	// finds the tab.
	go func() { _, _ = ts.agentTools("token", "", "", "list_designs", json.RawMessage(`{}`)) }()
	req, _ := http.NewRequest(http.MethodGet, ts.http.URL+"/api/calls", nil) //nolint:noctx // a test request
	req.Header.Set("X-Blueline-Session", id)
	calls, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = calls.Body.Close() }()
	var c struct {
		ClientID string `json:"clientId"`
		Name     string `json:"name"`
	}
	if err := json.NewDecoder(calls.Body).Decode(&c); err != nil || c.ClientID != "token" || c.Name != "list_designs" {
		t.Errorf("the turn's tool call reached the tab as %+v, %v", c, err)
	}
}

func toStrings(v any) []string {
	items, _ := v.([]any)
	out := make([]string, len(items))
	for i, item := range items {
		out[i], _ = item.(string)
	}
	return out
}

func TestLinksToFilesOutsideTheRootsAreRefused(t *testing.T) {
	ts := newTestServer(t)
	id := ts.openSession(t)
	// Beside the project, on its volume, as a hard link needs.
	outside := filepath.Join(filepath.Dir(ts.project), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(ts.project, ".blueline", "home.ble")
	if err := os.WriteFile(inside, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ op, target string }{
		{"link", outside},
		{"symlink", outside},
		{"symlink", "../secret.txt"},
	} {
		path := filepath.Join(ts.project, "escape")
		if res, _, _ := ts.call(t, id, "api/fs/"+c.op, map[string]any{"path": path, "target": c.target}, nil); res["error"] != "EACCES" {
			t.Errorf("%s to %s = %v, want EACCES", c.op, c.target, res)
		}
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("%s to %s made %s: %v", c.op, c.target, path, err)
		}
	}
	if res, _, _ := ts.call(t, id, "api/fs/link", map[string]any{"path": filepath.Join(ts.project, "copy.ble"), "target": inside}, nil); res["error"] != nil {
		t.Errorf("link inside the project = %v", res)
	}
}

func TestAFolderSwappedForALinkCannotLeadOutOfTheRoots(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("making links needs privileges on Windows")
	}
	ts := newTestServer(t)
	id := ts.openSession(t)
	folder := filepath.Join(ts.project, "folder")
	outside := filepath.Join(filepath.Dir(ts.project), "outside")
	for dir, content := range map[string]string{folder: "inside", outside: "secret"} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "file"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(folder, "file")
	if _, data, _ := ts.call(t, id, "api/fs/open", map[string]any{"path": file}, nil); string(data) != "inside" {
		t.Fatalf("open before the swap = %q", data)
	}
	// Swapped right after a call checked the path, as a racing call could.
	if err := os.Rename(folder, folder+"-moved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, folder); err != nil {
		t.Fatal(err)
	}
	if res, data, _ := ts.call(t, id, "api/fs/open", map[string]any{"path": file}, nil); res["error"] == nil || len(data) != 0 {
		t.Fatalf("open through the swapped folder = %v %q, want an error", res, data)
	}
}

func TestRenamingBetweenRootsIsACrossDeviceMove(t *testing.T) {
	ts := newTestServer(t)
	id := ts.openSession(t)
	from := filepath.Join(ts.project, ".blueline", "home.ble")
	if err := os.WriteFile(from, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(ts.files.fixed[2], "home.ble")
	if res, _, _ := ts.call(t, id, "api/fs/rename", map[string]any{"path": from, "to": to}, nil); res["error"] != "EXDEV" {
		t.Fatalf("rename into the temporary folder = %v, want EXDEV", res)
	}
	if _, err := os.Stat(from); err != nil {
		t.Fatalf("the design moved: %v", err)
	}
}
