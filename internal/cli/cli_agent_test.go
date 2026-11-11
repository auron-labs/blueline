package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"penpoc/internal/agent"
	"penpoc/internal/libraries"
	"penpoc/internal/pen"
	"penpoc/internal/tools"
	"strings"
	"syscall"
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
		return func() string { *target = old; w.Close(); return <-done }
	}
	if stdin != "" {
		r, w, _ := os.Pipe()
		go func() { io.WriteString(w, stdin); w.Close() }()
		old := os.Stdin
		os.Stdin = r
		defer func() { os.Stdin = old }()
	}
	readOut, readErr := capture(&os.Stdout), capture(&os.Stderr)
	handled, code := Run(args)
	stdout, stderr = readOut(), readErr()
	if !handled {
		t.Fatalf("%v was not handled as a command", args)
	}
	return stdout, stderr, code
}

func newProjectDir(t *testing.T) (root, design string) {
	t.Helper()
	root = pen.CanonicalDocumentPath(t.TempDir())
	if err := os.Mkdir(filepath.Join(root, ".pen"), 0o755); err != nil {
		t.Fatal(err)
	}
	return root, filepath.Join(root, ".pen", "login.pen")
}

func frameNames(t *testing.T, path string) []string {
	t.Helper()
	d, err := tools.LoadDesign(path)
	if err != nil {
		t.Fatalf("%s is not a valid design: %v", path, err)
	}
	var names []string
	d.EachNode(func(n *pen.Node) bool {
		if name, ok := n.Props["name"].(string); ok && n.Type == "frame" {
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
	if names := frameNames(t, filepath.Join(root, ".pen", "Second.pen")); len(names) != 1 || names[0] != "Second" {
		t.Fatalf("created design has frames %v", names)
	}
	if !strings.Contains(stderr, "Add a login frame") || !strings.Contains(stderr, "Starting.") {
		t.Fatalf("activity was not streamed:\n%s", stderr)
	}

	inv := readInvocation(t, log)
	if inv.after("--cd") != root || inv.after("--model") != "fake-1" {
		t.Fatalf("agent started with %v", inv.Args)
	}
	for _, want := range []string{agent.Instructions, "Current design: " + out, "Project: " + filepath.Base(root), "design a login"} {
		if !strings.Contains(inv.Prompt, want) {
			t.Fatalf("prompt lacks %q:\n%s", want, inv.Prompt)
		}
	}
}

func TestAgentCommandAddsAndBindsALibraryWithTheLibraryTools(t *testing.T) {
	installFakeCodex(t, "libraries")
	root, out := newProjectDir(t)
	system := pen.NewDesignSystem("Acme")
	system.Variables = map[string]*pen.Variable{"brand": {Type: "color", Value: "#1F6FEB"}}
	if err := tools.WriteDesign(filepath.Join(root, ".pen", "Acme.lib.pen"), system); err != nil {
		t.Fatal(err)
	}
	store, err := libraries.DefaultStore()
	if err != nil {
		t.Fatal(err)
	}
	kit, err := store.Create("Kit")
	if err != nil {
		t.Fatal(err)
	}
	_, doc, err := store.Read(kit.ID)
	if err != nil {
		t.Fatal(err)
	}
	doc.AddChild(nil, &pen.Node{ID: "button", Type: "frame", Props: map[string]any{"name": "Button", "reusable": true, "width": 80, "height": 40, "fill": "$primary"}})
	if err := libraries.Save(kit.Path, doc); err != nil {
		t.Fatal(err)
	}

	if _, stderr, code := runCLI(t, "", "agent", "-o", out, "-p", "add Kit and bind it to Acme"); code != 0 {
		t.Fatalf("exit %d\n%s", code, stderr)
	}
	saved, err := tools.LoadDesign(out)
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
	saved.EachNode(func(n *pen.Node) bool {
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
	os.WriteFile(notes, []byte("brand colour is teal"), 0o644)
	binary := filepath.Join(t.TempDir(), "blob.bin")
	os.WriteFile(binary, []byte{0, 1, 2}, 0o644)

	if _, stderr, code := runCLI(t, "", "agent", "-o", out, "-f", binary, "-p", "x"); code != exitUsage || !strings.Contains(stderr, "binary file") {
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
	in := filepath.Join(dir, "in.pen")
	if err := tools.WriteDesign(in, pen.NewDocument()); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(in)
	out := filepath.Join(dir, "nested", "out.pen")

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
	if _, stderr, code := runCLI(t, "", "agent", "-o", out, "-p", "design"); code != exitFailed || !strings.Contains(stderr, "the model is unavailable") {
		t.Fatalf("a failing agent gave exit %d: %s", code, stderr)
	}
	if frameNames(t, out) != nil {
		t.Fatal("a failed run left a broken design")
	}
	if _, _, code := runCLI(t, "", "agent", "-o", out); code != exitUsage {
		t.Fatalf("no prompt gave exit %d", code)
	}
	if _, _, code := runCLI(t, "", "agent", "-p", "design"); code != exitUsage {
		t.Fatalf("no --out gave exit %d", code)
	}
	if _, _, code := runCLI(t, "", "agent", "-o", out, "-p", "x", "--agent", "nobody"); code != exitFailed {
		t.Fatalf("an unknown agent gave exit %d", code)
	}

	t.Setenv("PATH", t.TempDir())
	if _, stderr, code := runCLI(t, "", "agent", "-o", out, "-p", "design"); code != exitFailed || !strings.Contains(stderr, "no supported local agents") {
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
	if !strings.Contains(stderr, "denied: Delete design (login.pen)") || !strings.Contains(stderr, "declined") {
		t.Fatalf("the denial was not reported:\n%s", stderr)
	}
}

func TestAgentCommandInterruptKeepsAValidDesign(t *testing.T) {
	installFakeCodex(t, "wait")
	ready := filepath.Join(t.TempDir(), "ready")
	t.Setenv(fakeReadyEnv, ready)
	_, out := newProjectDir(t)
	go func() {
		for range 500 {
			if _, err := os.Stat(ready); err == nil {
				syscall.Kill(os.Getpid(), syscall.SIGINT)
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()
	if _, stderr, code := runCLI(t, "", "agent", "-o", out, "-p", "design"); code != exitInterrupted {
		t.Fatalf("exit %d\n%s", code, stderr)
	}
	if names := frameNames(t, out); len(names) != 1 {
		t.Fatalf("the interrupted run left frames %v", names)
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

func TestInteractiveCallsToolsHeadlessly(t *testing.T) {
	_, design := newProjectDir(t)
	if err := tools.WriteDesign(design, pen.NewDocument()); err != nil {
		t.Fatal(err)
	}
	quote := func(v string) string { b, _ := json.Marshal(v); return string(b) }
	script := strings.Join([]string{
		`execute {"filePath":` + quote(design) + `,"input":"doc.create('frame', {name:'Home', x:0, y:0, width:200, height:100, fill:'#336699'})"}`,
		`get_screenshot {"filePath":` + quote(design) + `}`,
		`check_design {"filePath":` + quote(design) + `}`,
		`create_design {"name":"Other"}`,
		`browser {"action":"load-page","url":"https://example.com","filePath":` + quote(design) + `}`,
		`delete_design {"filePath":` + quote(design) + `}`,
		`save {"filePath":` + quote(design) + `}`,
		`exit`,
	}, "\n")
	stdout, stderr, code := runCLI(t, script, "interactive", "-i", design)
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, stderr)
	}
	for _, want := range []string{"image image/png", `"ok": true`, "Other.pen"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("stdout lacks %q:\n%s", want, stdout)
		}
	}
	if !strings.Contains(stderr, "needs the Penpoc app") || !strings.Contains(stderr, "denied: Delete design") {
		t.Fatalf("stderr:\n%s", stderr)
	}
	if names := frameNames(t, design); len(names) != 1 || names[0] != "Home" {
		t.Fatalf("saved design has frames %v", names)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(design), "Other.pen")); err != nil {
		t.Fatal("create_design wrote nothing")
	}
}
