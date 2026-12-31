package toolhost

import (
	"blueline/internal/ble"
	"blueline/internal/designfile"
	"blueline/internal/poll"
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// hostOn is a second headless host on the project of h, standing in for
// another process.
func hostOn(t *testing.T, h *Host) func(name string, args map[string]any) (map[string]any, string) {
	t.Helper()
	other := NewHeadlessHost(h.env.(*headlessEnv).project, RefuseToAsk)
	t.Cleanup(other.StopWatching)
	cs := connectMCP(t, other)
	return func(name string, args map[string]any) (map[string]any, string) {
		t.Helper()
		res := callTool(t, cs, name, args)
		text := resultText(t, res)
		if res.IsError {
			return nil, text
		}
		return map[string]any{"text": text}, ""
	}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if poll.Until(ctx, 10*time.Millisecond, ok) != nil {
		t.Fatalf("timed out waiting for %s", what)
	}
}

// addRect adds a rectangle named name through the tools and saves.
func addRect(t *testing.T, call func(string, map[string]any) (map[string]any, string), path, name string) {
	t.Helper()
	if _, text := call("execute", map[string]any{"filePath": path, "input": "doc.create('rectangle',{name:'" + name + "',width:10,height:10})"}); text != "" {
		t.Fatal(text)
	}
	if _, text := call("save", map[string]any{"filePath": path}); text != "" {
		t.Fatal(text)
	}
}

func fileHas(path string, names ...string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	for _, n := range names {
		if !strings.Contains(string(data), n) {
			return false
		}
	}
	return true
}

// waitForReload waits until the host has noticed an external change, which
// shows as a pending note or a swapped session.
func waitForReload(t *testing.T, h *Host, path string, old any) {
	t.Helper()
	eventually(t, "the change on disk to be noticed", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.syncWithDisk()
		return h.Session(path) != old
	})
}

func TestHeadlessKeepsEditsFromAnotherProcess(t *testing.T) {
	call, _, h := headlessFixture(t)
	t.Cleanup(h.StopWatching)
	created, text := call("create_design", map[string]any{"name": "Shared"})
	if text != "" {
		t.Fatal(text)
	}
	path := created["filePath"].(string)
	if _, text := call("save", map[string]any{"filePath": path}); text != "" {
		t.Fatal(text)
	}
	other := hostOn(t, h)
	if _, text := other("open_design", map[string]any{"filePath": path}); text != "" {
		t.Fatal(text)
	}
	addRect(t, other, path, "FromOther")
	eventually(t, "the other host's save", func() bool { return fileHas(path, "FromOther") })

	// The first host's session is replaced once it notices the change.
	h.mu.Lock()
	old := h.Session(path)
	h.mu.Unlock()
	waitForReload(t, h, path, old)

	addRect(t, call, path, "FromFirst")
	if !fileHas(path, "FromOther", "FromFirst") {
		t.Fatal("the file lost an edit")
	}
}

// A system with no watches left gives the host no watcher.
func TestHeadlessSeesChangesWithoutAWatcher(t *testing.T) {
	call, _, h := headlessFixture(t)
	h.disk.started = true // as after a watcher could not be made
	created, text := call("create_design", map[string]any{"name": "Shared"})
	if text != "" {
		t.Fatal(text)
	}
	path := created["filePath"].(string)
	addRect(t, call, path, "FromFirst")
	other := hostOn(t, h)
	if _, text := other("open_design", map[string]any{"filePath": path}); text != "" {
		t.Fatal(text)
	}
	addRect(t, other, path, "FromOther")

	// The next call works on what the other host saved.
	addRect(t, call, path, "Later")
	if !fileHas(path, "FromFirst", "FromOther", "Later") {
		t.Fatal("the file lost an edit")
	}
	// Its own saves are not taken for another writer's.
	h.mu.Lock()
	defer h.mu.Unlock()
	mine := h.Session(path)
	h.syncWithDisk()
	if h.Session(path) != mine {
		t.Fatal("the host reloaded a file it wrote itself")
	}
}

func TestHeadlessOwnSavesAreNotExternalChanges(t *testing.T) {
	call, _, h := headlessFixture(t)
	t.Cleanup(h.StopWatching)
	created, text := call("create_design", map[string]any{"name": "Mine"})
	if text != "" {
		t.Fatal(text)
	}
	path := created["filePath"].(string)
	addRect(t, call, path, "One")
	h.mu.Lock()
	first := h.Session(path)
	h.mu.Unlock()
	eventually(t, "the save's file events", func() bool {
		h.disk.mu.Lock()
		defer h.disk.mu.Unlock()
		return h.disk.changed[path]
	})
	if _, text := call("execute", map[string]any{"filePath": path, "input": "doc.create('rectangle',{name:'Two',width:10,height:10})"}); text != "" {
		t.Fatal(text)
	}
	if _, text := call("save", map[string]any{"filePath": path}); text != "" {
		t.Fatal(text)
	}
	if !fileHas(path, "One", "Two") {
		t.Fatal("the file lost an edit")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.Session(path) != first {
		t.Fatal("the host reloaded a file it wrote itself")
	}
}

func TestHeadlessDiscardsUnsavedEditsOnceWhenFileChanges(t *testing.T) {
	call, _, h := headlessFixture(t)
	t.Cleanup(h.StopWatching)
	created, text := call("create_design", map[string]any{"name": "Contested"})
	if text != "" {
		t.Fatal(text)
	}
	path := created["filePath"].(string)
	if _, text := call("save", map[string]any{"filePath": path}); text != "" {
		t.Fatal(text)
	}
	if _, text := call("execute", map[string]any{"filePath": path, "input": "doc.create('rectangle',{name:'Unsaved',width:10,height:10})"}); text != "" {
		t.Fatal(text)
	}
	other := hostOn(t, h)
	if _, text := other("open_design", map[string]any{"filePath": path}); text != "" {
		t.Fatal(text)
	}
	addRect(t, other, path, "OnDisk")

	var failure string
	eventually(t, "the discard to be reported", func() bool {
		_, failure = call("execute", map[string]any{"filePath": path, "input": "1"})
		return failure != ""
	})
	if !strings.Contains(failure, "unsaved edits made here were discarded") || !strings.Contains(failure, path) {
		t.Fatalf("failure: %q", failure)
	}
	if _, text := call("execute", map[string]any{"filePath": path, "input": "doc.create('rectangle',{name:'After',width:10,height:10})"}); text != "" {
		t.Fatalf("the call after the report failed: %s", text)
	}
	if _, text := call("save", map[string]any{"filePath": path}); text != "" {
		t.Fatal(text)
	}
	if !fileHas(path, "OnDisk", "After") || fileHas(path, "Unsaved") {
		t.Fatal("the file should hold the disk version plus the later edit only")
	}
}

func TestHeadlessSeesChangedDesignSystem(t *testing.T) {
	call, root, h := headlessFixture(t)
	t.Cleanup(h.StopWatching)
	created, text := call("create_design", map[string]any{"name": "Home", "designSystem": "Romlin"})
	if text != "" {
		t.Fatal(text)
	}
	home := created["filePath"].(string)
	if _, text := call("save", map[string]any{"filePath": home}); text != "" {
		t.Fatal(text)
	}
	system := root + "/.blueline/Romlin.lib.ble"
	if _, text := call("open_design", map[string]any{"filePath": system}); text != "" {
		t.Fatal(text)
	}

	d := ble.NewDesignSystem("Romlin")
	d.AddChild(nil, ble.NewNode("button", "frame", map[string]any{"reusable": true, "width": 120, "height": 40}))
	d.AddChild(nil, ble.NewNode("banner", "frame", map[string]any{"reusable": true, "width": 300, "height": 60}))
	if _, err := designfile.Write(system, d); err != nil {
		t.Fatal(err)
	}

	eventually(t, "the attached design to see the new system", func() bool {
		out, text := call("get_style", map[string]any{"name": "document", "filePath": home})
		if text != "" {
			t.Fatal(text)
		}
		components, _ := out["designSystem"].(map[string]any)["components"].(map[string]any)
		return components["Romlin:banner"] != nil
	})
}
