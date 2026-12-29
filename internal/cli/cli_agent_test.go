package cli

import (
	"blueline/internal/agent"
	"blueline/internal/agentchat"
	"blueline/internal/ble"
	"blueline/internal/cliexit"
	"blueline/internal/daemon"
	"blueline/internal/daemon/server"
	"blueline/internal/designfile"
	"blueline/internal/docpath"
	"blueline/internal/libraries"
	"blueline/internal/toolbus"
	"blueline/internal/toolspec"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func runCLI(t *testing.T, stdin string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	capture := func(target **os.File) (read func() string) {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		old := *target
		*target = w
		done := make(chan string)
		go func() { b, _ := io.ReadAll(r); done <- string(b) }()
		return func() string {
			*target = old
			if err := w.Close(); err != nil {
				t.Error(err)
			}
			return <-done
		}
	}
	if stdin != "" {
		r, w, _ := os.Pipe()
		go func() {
			_, err := io.WriteString(w, stdin)
			if err := errors.Join(err, w.Close()); err != nil {
				t.Error(err)
			}
		}()
		old := os.Stdin
		os.Stdin = r
		defer func() { os.Stdin = old }()
	}
	readOut, readErr := capture(&os.Stdout), capture(&os.Stderr)
	code = Run(args)
	stdout, stderr = readOut(), readErr()
	return stdout, stderr, code
}

func newProjectDir(t *testing.T) (root, design string) {
	t.Helper()
	root = docpath.Canonical(t.TempDir())
	if err := os.Mkdir(filepath.Join(root, ".blueline"), 0o755); err != nil {
		t.Fatal(err)
	}
	return root, filepath.Join(root, ".blueline", "login.ble")
}

func frameNames(t *testing.T, path string) []string {
	t.Helper()
	d, err := designfile.Load(path)
	if err != nil {
		t.Fatalf("%s is not a valid design: %v", path, err)
	}
	var names []string
	d.EachNode(func(n *ble.Node) bool {
		if name, ok := n.Value("name").(string); ok && n.Type == "frame" {
			names = append(names, name)
		}
		return true
	})
	return names
}

func TestAgentCommandDesignsAndSaves(t *testing.T) {
	log := installFakeCodex(t, "design")
	root, out := newProjectDir(t)

	stdout, stderr, code := runCLI(t, "", "agent", "-o", out, "-p", "design a login", "--model", "fake-1", "--effort", "low")
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, stderr)
	}
	if strings.TrimSpace(stdout) != out {
		t.Fatalf("stdout=%q, want the design path", stdout)
	}
	if names := frameNames(t, out); len(names) != 1 || names[0] != "Login" {
		t.Fatalf("saved design has frames %v", names)
	}
	if names := frameNames(t, filepath.Join(root, ".blueline", "Second.ble")); len(names) != 1 || names[0] != "Second" {
		t.Fatalf("created design has frames %v", names)
	}
	if !strings.Contains(stderr, "Add a login frame") || !strings.Contains(stderr, "Starting.") {
		t.Fatalf("activity was not streamed:\n%s", stderr)
	}

	inv := readInvocation(t, log)
	if inv.after("--cd") != root || inv.after("--model") != "fake-1" {
		t.Fatalf("agent started with %v", inv.Args)
	}
	for _, want := range []string{toolspec.AgentInstructions, "Current design: " + out, "Project: " + filepath.Base(root), "design a login"} {
		if !strings.Contains(inv.Prompt, want) {
			t.Fatalf("prompt lacks %q:\n%s", want, inv.Prompt)
		}
	}
}

func TestAgentCommandAddsAndBindsALibraryWithTheLibraryTools(t *testing.T) {
	installFakeCodex(t, "libraries")
	root, out := newProjectDir(t)
	system := ble.NewDesignSystem("Acme")
	system.Variables = map[string]*ble.Variable{"brand": {Type: "color", Value: "#1F6FEB"}}
	if _, err := designfile.Write(filepath.Join(root, ".blueline", "Acme.lib.ble"), system); err != nil {
		t.Fatal(err)
	}
	store, err := libraries.DefaultStore()
	if err != nil {
		t.Fatal(err)
	}
	kit, err := store.CreateWith("Kit", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, doc, err := store.Read(kit.ID)
	if err != nil {
		t.Fatal(err)
	}
	doc.AddChild(nil, ble.NewNode("button", "frame", map[string]any{"name": "Button", "reusable": true, "width": 80, "height": 40, "fill": "$primary"}))
	if err := libraries.Save(kit.Path, doc); err != nil {
		t.Fatal(err)
	}

	if _, stderr, code := runCLI(t, "", "agent", "-o", out, "-p", "add Kit and bind it to Acme"); code != 0 {
		t.Fatalf("exit %d\n%s", code, stderr)
	}
	saved, err := designfile.Load(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Imports) != 1 || saved.FindLocal("button") != nil {
		t.Fatalf("saved design imports %v", saved.Imports)
	}
	contexts := saved.LibraryContexts()
	if len(contexts) != 1 || contexts[0].Name != "Kit" || len(contexts[0].Components) != 1 {
		t.Fatalf("saved design libraries: %+v", contexts)
	}
	var placed bool
	saved.EachNode(func(n *ble.Node) bool {
		placed = placed || n.RefID() == contexts[0].Alias+":button"
		return true
	})
	if !placed {
		t.Fatal("the Button instance was not saved")
	}
	for _, state := range contexts[0].Contract {
		if state.Name == "primary" && (!state.Bound || state.Issue != "") {
			t.Fatalf("primary is not bound to Acme's brand: %+v", state)
		}
	}
}

func TestAgentCommandAttachesFiles(t *testing.T) {
	log := installFakeCodex(t, "design")
	_, out := newProjectDir(t)
	notes := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(notes, []byte("brand colour is teal"), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(t.TempDir(), "blob.bin")
	if err := os.WriteFile(binary, []byte{0, 1, 2}, 0o644); err != nil {
		t.Fatal(err)
	}

	if _, stderr, code := runCLI(t, "", "agent", "-o", out, "-f", binary, "-p", "x"); code != cliexit.Usage || !strings.Contains(stderr, "binary file") {
		t.Fatalf("a binary attachment gave exit %d: %s", code, stderr)
	}
	if _, stderr, code := runCLI(t, "", "agent", "-o", out, "-f", notes, "--", "-p", "is", "not", "a flag"); code != 0 {
		t.Fatalf("exit %d\n%s", code, stderr)
	}
	prompt := readInvocation(t, log).Prompt
	if !strings.Contains(prompt, "-p is not a flag") || !strings.Contains(prompt, "brand colour is teal") {
		t.Fatalf("prompt after -- or the attached text is missing:\n%s", prompt)
	}
}

func TestAgentCommandLeavesInputUnchanged(t *testing.T) {
	installFakeCodex(t, "edit")
	dir := t.TempDir()
	in := filepath.Join(dir, "in.ble")
	if _, err := designfile.Write(in, ble.NewDocument()); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(in)
	out := filepath.Join(dir, "nested", "out.ble")

	if _, stderr, code := runCLI(t, "", "agent", "-i", in, "-o", out, "-p", "design"); code != 0 {
		t.Fatalf("exit %d\n%s", code, stderr)
	}
	if after, _ := os.ReadFile(in); !bytes.Equal(before, after) {
		t.Fatal("the input design was changed")
	}
	if names := frameNames(t, out); len(names) != 1 {
		t.Fatalf("output has frames %v", names)
	}

	// An existing output that differs from the input is not replaced silently.
	kept, _ := os.ReadFile(out)
	if _, stderr, code := runCLI(t, "", "agent", "-i", in, "-o", out, "-p", "design"); code == 0 || !strings.Contains(stderr, "--force") {
		t.Fatalf("overwrote an existing output: exit %d, %s", code, stderr)
	}
	if now, _ := os.ReadFile(out); !bytes.Equal(kept, now) {
		t.Fatal("the refused run changed the output")
	}
	if _, stderr, code := runCLI(t, "", "agent", "-i", in, "-o", out, "-p", "design", "--force"); code != 0 {
		t.Fatalf("--force: exit %d\n%s", code, stderr)
	}
	// In place is allowed, and the input is then the output.
	if _, stderr, code := runCLI(t, "", "agent", "-i", out, "-o", out, "-p", "design"); code != 0 {
		t.Fatalf("in place: exit %d\n%s", code, stderr)
	}
	if names := frameNames(t, out); len(names) != 2 {
		t.Fatalf("in-place edit has frames %v", names)
	}
}

func TestAgentCommandFailuresExitNonzero(t *testing.T) {
	installFakeCodex(t, "fail")
	_, out := newProjectDir(t)
	if _, stderr, code := runCLI(t, "", "agent", "-o", out, "-p", "design"); code != cliexit.Failed || !strings.Contains(stderr, "the model is unavailable") {
		t.Fatalf("a failing agent gave exit %d: %s", code, stderr)
	}
	if frameNames(t, out) != nil {
		t.Fatal("a failed run left a broken design")
	}
	if _, _, code := runCLI(t, "", "agent", "-o", out); code != cliexit.Usage {
		t.Fatalf("no prompt gave exit %d", code)
	}
	if _, _, code := runCLI(t, "", "agent", "-p", "design"); code != cliexit.Usage {
		t.Fatalf("no --out gave exit %d", code)
	}
	if _, _, code := runCLI(t, "", "agent", "-o", out, "-p", "x", "--agent", "nobody"); code != cliexit.Failed {
		t.Fatalf("an unknown agent gave exit %d", code)
	}

	t.Setenv("PATH", t.TempDir())
	if _, stderr, code := runCLI(t, "", "agent", "-o", out, "-p", "design"); code != cliexit.Failed || !strings.Contains(stderr, "no supported local agents") {
		t.Fatalf("no agent installed gave exit %d: %s", code, stderr)
	}
}

func TestAgentCommandDeniesDeletion(t *testing.T) {
	installFakeCodex(t, "delete")
	_, out := newProjectDir(t)
	_, stderr, code := runCLI(t, "", "agent", "-o", out, "-p", "delete it")
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, stderr)
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatalf("the design was deleted: %v", err)
	}
	if !strings.Contains(stderr, "denied: Delete design (login.ble)") || !strings.Contains(stderr, "declined") {
		t.Fatalf("the denial was not reported:\n%s", stderr)
	}
}

func TestAgentCommandExports(t *testing.T) {
	installFakeCodex(t, "design")
	_, out := newProjectDir(t)
	image := filepath.Join(t.TempDir(), "shot.png")
	stdout, stderr, code := runCLI(t, "", "agent", "-o", out, "-p", "design", "--export", image, "--export-scale", "1")
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, stderr)
	}
	if lines := strings.Fields(stdout); len(lines) != 2 || lines[0] != image || lines[1] != out {
		t.Fatalf("stdout=%q", stdout)
	}
	if raw, _ := os.ReadFile(image); !bytes.HasPrefix(raw, []byte("\x89PNG")) {
		t.Fatal("the export is not a PNG")
	}
	// An existing design can be exported without an agent.
	svg := filepath.Join(t.TempDir(), "design.svg")
	if _, stderr, code := runCLI(t, "", "agent", "-i", out, "--export", svg, "--export-type", "svg"); code != 0 {
		t.Fatalf("export only: exit %d\n%s", code, stderr)
	}
	if raw, _ := os.ReadFile(svg); !bytes.Contains(raw, []byte("<svg")) {
		t.Fatal("the export is not an SVG")
	}
}

func TestAgentCommandListsAgentsAndModels(t *testing.T) {
	installFakeCodex(t, "design")
	stdout, stderr, code := runCLI(t, "", "agent", "--list-agents")
	if code != 0 || strings.TrimSpace(stdout) != "Codex · CLI" {
		t.Fatalf("exit %d, stdout %q, stderr %s", code, stdout, stderr)
	}
	stdout, stderr, code = runCLI(t, "", "agent", "--list-models", "--agent", "codex")
	want := "model\tfake-1\tFake One\tdefault\neffort\tlow\tLow\neffort\tmedium\tMedium\tdefault\n"
	if code != 0 || stdout != want {
		t.Fatalf("exit %d, stdout %q, stderr %s", code, stdout, stderr)
	}
}

// shortDir is a temp dir with a path short enough for a unix socket.
func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "cq") //nolint:usetesting // t.TempDir paths include the test name and can pass the socket path limit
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

// useInProcessDaemon isolates the home folder and makes a daemon spawn run the
// daemon in this process, released when the test ends.
func useInProcessDaemon(t *testing.T) {
	t.Helper()
	home := shortDir(t)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	var running sync.WaitGroup
	previous := daemon.Spawn
	daemon.Spawn = func() error {
		running.Go(func() { _ = server.Run("127.0.0.1:0") })
		return nil
	}
	t.Cleanup(func() {
		daemon.Spawn = previous
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := daemon.Stop(ctx); err != nil {
			if _, ok := errors.AsType[*toolbus.DialError](err); !ok {
				t.Errorf("release the daemon: %v", err)
			}
		}
		running.Wait()
	})
}

func TestInteractiveCallsToolsThroughTheOwner(t *testing.T) {
	useInProcessDaemon(t)
	_, design := newProjectDir(t)
	if _, err := designfile.Write(design, ble.NewDocument()); err != nil {
		t.Fatal(err)
	}
	quote := func(v string) string { b, _ := json.Marshal(v); return string(b) }
	// Calls without a filePath, after another design was opened, act on the shell's design.
	script := strings.Join([]string{
		`create_design {"name":"Other"}`,
		`execute {"input":"doc.create('frame', {name:'Home', x:0, y:0, width:200, height:100, fill:'#336699'})"}`,
		`get_screenshot`,
		`check_design {"filePath":` + quote(design) + `}`,
		`browser {"action":"load-page","url":"https://example.com","filePath":` + quote(design) + `}`,
		`delete_design {"filePath":` + quote(design) + `}`,
		`tools`,
		`save`,
		`exit`,
	}, "\n")
	stdout, stderr, code := runCLI(t, script, "interactive", "-i", design)
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, stderr)
	}
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	var shot struct {
		Image string `json:"image"`
	}
	if len(lines) < 5 || json.Unmarshal([]byte(lines[2]), &shot) != nil {
		t.Fatalf("want one JSON line per successful call:\n%s", stdout)
	}
	if png, err := os.ReadFile(shot.Image); err != nil || !bytes.HasPrefix(png, []byte("\x89PNG")) {
		t.Fatalf("get_screenshot wrote no PNG at %q: %v", shot.Image, err)
	}
	if err := os.Remove(shot.Image); err != nil {
		t.Error(err)
	}
	if !strings.Contains(lines[0], "Other.ble") {
		t.Fatalf("create_design printed %s", lines[0])
	}
	if !slices.Contains(lines, "execute") || !slices.Contains(lines, "save") {
		t.Fatalf("tools listed:\n%s", stdout)
	}
	if !strings.Contains(stderr, "needs the Blueline app") || !strings.Contains(stderr, "delete_design:") || strings.Contains(stderr, "discarded") {
		t.Fatalf("stderr:\n%s", stderr)
	}
	if names := frameNames(t, design); len(names) != 1 || names[0] != "Home" {
		t.Fatalf("saved design has frames %v", names)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(design), "Other.ble")); err != nil {
		t.Fatal("create_design wrote nothing")
	}
}

func TestInteractiveOutsideAProjectUsesAnInProcessHost(t *testing.T) {
	design := filepath.Join(t.TempDir(), "loose.ble")
	if _, err := designfile.Write(design, ble.NewDocument()); err != nil {
		t.Fatal(err)
	}
	script := `execute {"input":"doc.create('frame', {name:'Home', x:0, y:0, width:200, height:100})"}` + "\nexit\n"
	_, stderr, code := runCLI(t, script, "interactive", "-i", design)
	if code != 0 || !strings.Contains(stderr, "unsaved changes were discarded") {
		t.Fatalf("exit %d\n%s", code, stderr)
	}
	if names := frameNames(t, design); len(names) != 0 {
		t.Fatalf("unsaved changes were written: %v", names)
	}
}

func TestExecRunsASnippetAndSaves(t *testing.T) {
	useInProcessDaemon(t)
	_, design := newProjectDir(t)
	if _, err := designfile.Write(design, ble.NewDocument()); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "home.js")
	if err := os.WriteFile(script, []byte(`return doc.createTree(null, {type: "frame", id: "home", name: "Home", width: 200, height: 100})`), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, code := runCLI(t, "", "exec", design, script)
	if code != 0 || strings.TrimSpace(stdout) != `{"ok":true,"result":"home"}` {
		t.Fatalf("exit %d, stdout %q, stderr %s", code, stdout, stderr)
	}
	if names := frameNames(t, design); len(names) != 1 || names[0] != "Home" {
		t.Fatalf("saved design has frames %v", names)
	}

	before, _ := os.ReadFile(design)
	_, stderr, code = runCLI(t, `doc.create("frame", {name: "Second"}); doc.remove("ghost") || missing()`, "exec", design, "-")
	if code != cliexit.Failed || !strings.Contains(stderr, "missing") || strings.Contains(stderr, "editId") {
		t.Fatalf("failed snippet: exit %d, stderr %s", code, stderr)
	}
	if after, _ := os.ReadFile(design); !bytes.Equal(before, after) {
		t.Fatal("a failed snippet changed the file")
	}
}

func TestExecOutsideAProjectUsesAnInProcessHost(t *testing.T) {
	design := filepath.Join(t.TempDir(), "loose.ble")
	if _, err := designfile.Write(design, ble.NewDocument()); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := runCLI(t, `doc.create("frame", {name: "Home"})`, "exec", design, "-")
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, stderr)
	}
	if names := frameNames(t, design); len(names) != 1 || names[0] != "Home" {
		t.Fatalf("saved design has frames %v", names)
	}
	_, stderr, code = runCLI(t, `missing()`, "exec", design, "-")
	if code != cliexit.Failed || !strings.Contains(stderr, "missing") || strings.Contains(stderr, "editId") {
		t.Fatalf("failed snippet: exit %d, stderr %s", code, stderr)
	}
}

func TestExecKeepsAnotherClientsUnsavedEdits(t *testing.T) {
	useInProcessDaemon(t)
	root, design := newProjectDir(t)
	if _, err := designfile.Write(design, ble.NewDocument()); err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]string{"filePath": design, "input": `doc.create("frame", {name: "FromMCP"})`})
	if _, err := (&daemon.Client{ID: "mcp-test", MayStart: true}).Call(context.Background(), root, "", "execute", payload); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := runCLI(t, `doc.create("frame", {name: "FromExec"})`, "exec", design, "-")
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, stderr)
	}
	names := frameNames(t, design)
	slices.Sort(names)
	if !slices.Equal(names, []string{"FromExec", "FromMCP"}) {
		t.Fatalf("saved design has frames %v", names)
	}
}

// A provider may send a call without an ID; the stream still prints it.
func TestAgentStreamPrintsACallWithoutAnID(t *testing.T) {
	var out strings.Builder
	s := &agentStream{w: &out, turn: agentchat.NewTurn(time.Now())}
	s.event(agent.Event{Call: &agent.Call{Name: "execute", Status: agent.ToolRunning}})
	s.event(agent.Event{Call: &agent.Call{Status: agent.ToolFailed, Error: "boom"}})
	if got := out.String(); !strings.Contains(got, "tool:") || !strings.Contains(got, "boom") {
		t.Fatalf("stream printed %q", got)
	}
}
