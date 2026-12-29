package server

import (
	"blueline/internal/fonts"
	"blueline/internal/poll"
	"blueline/internal/testsupport/testhome"
	"blueline/internal/toolbus"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	remove := testhome.Set()
	if err := fonts.Register(); err != nil {
		panic(err)
	}
	code := m.Run()
	remove()
	os.Exit(code)
}

// shortDir is a temp dir with a path short enough for a unix socket.
func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "bd") //nolint:usetesting // t.TempDir paths include the test name and can pass the socket path limit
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

// testDaemon is a daemon running in this process on an isolated home folder.
type testDaemon struct {
	sock string
	exit chan error
}

// startDaemon runs the daemon on a fresh home folder and makes sure it has
// left before the test ends.
func startDaemon(t *testing.T) *testDaemon {
	t.Helper()
	return startDaemonAt(t, testAPIAddr)
}

// startDaemonAt is startDaemon serving the browser extension's API on apiAddr.
func startDaemonAt(t *testing.T, apiAddr string) *testDaemon {
	t.Helper()
	home := shortDir(t)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	d := &testDaemon{sock: appSocket(t), exit: make(chan error, 1)}
	go func() { d.exit <- Run(apiAddr) }()
	t.Cleanup(func() {
		if d.left() {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := toolbus.Release(ctx, d.sock); err != nil {
			t.Errorf("release at cleanup: %v", err)
		}
		d.waitLeft(t)
	})
	waitListening(t, d.sock)
	return d
}

// testAPIAddr is where daemons in tests serve the browser extension's API:
// any free port, never the one the developer's app uses.
const testAPIAddr = "127.0.0.1:0"

// waitListening waits until an owner answers on sock.
func waitListening(t *testing.T, sock string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if poll.Until(ctx, 10*time.Millisecond, func() bool {
		_, err := toolbus.QueryStatus(ctx, sock)
		return err == nil
	}) != nil {
		t.Fatal("nothing listened on the tool socket")
	}
}

func (d *testDaemon) left() bool {
	select {
	case err := <-d.exit:
		d.exit <- err
		return true
	default:
		return false
	}
}

func (d *testDaemon) waitLeft(t *testing.T) {
	t.Helper()
	select {
	case err := <-d.exit:
		d.exit <- err
		if err != nil {
			t.Errorf("Run returned %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the daemon did not leave")
	}
}

func (d *testDaemon) release(t *testing.T) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return toolbus.Release(ctx, d.sock)
}

func (d *testDaemon) call(client, root, tool string, args any) (map[string]any, error) {
	raw, _ := json.Marshal(args)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := toolbus.Call(ctx, d.sock, client, root, "", tool, raw)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if json.Unmarshal(out, &m) != nil {
		return map[string]any{}, nil // an image result is not an object
	}
	return m, nil
}

func (d *testDaemon) mustCall(t *testing.T, client, root, tool string, args any) map[string]any {
	t.Helper()
	out, err := d.call(client, root, tool, args)
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	return out
}

// newProject makes a project folder with a picture in it, under the test's
// home so it outlives the daemon's last save.
func newProject(t *testing.T) string {
	t.Helper()
	root, err := os.MkdirTemp(os.Getenv("HOME"), "p") //nolint:usetesting // must outlive the daemon, whose cleanup runs before t.TempDir is removed
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, ".blueline")
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // a test folder
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for x := range uint8(8) {
		for y := range uint8(8) {
			img.Set(int(x), int(y), color.RGBA{R: x * 30, G: y * 30, B: 200, A: 255})
		}
	}
	f, err := os.Create(filepath.Join(dir, "photo.png")) //nolint:gosec // a test file
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	return root
}

// createDesign makes a design in the project and returns its path.
func (d *testDaemon) createDesign(t *testing.T, root, name string) string {
	t.Helper()
	out := d.mustCall(t, "setup", root, "create_design", map[string]any{"name": name})
	path, _ := out["filePath"].(string)
	if path == "" {
		t.Fatalf("create_design returned %v", out)
	}
	return path
}

func (d *testDaemon) execute(t *testing.T, client, root, path, input string) map[string]any {
	t.Helper()
	return d.mustCall(t, client, root, "execute", map[string]any{"filePath": path, "input": input, "description": "Edit"})
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestProjectsStayApartWhenCalledInParallel(t *testing.T) {
	d := startDaemon(t)
	roots := []string{newProject(t), newProject(t)}
	names := []string{"alpha", "beta"}
	errc := make(chan error, len(roots))
	for i, root := range roots {
		go func() {
			errc <- func() error {
				path := d.createDesign(t, root, names[i])
				if _, err := d.call("c"+names[i], root, "execute", map[string]any{"filePath": path, "description": "Add content", "input": `
					doc.create("rectangle", {width: 80, height: 60, fill: {type: "image", url: "./photo.png", mode: "cover"}});
					doc.create("text", {content: "Hello", fontFamily: "Inter", fontSize: 18, x: 10, y: 70});`}); err != nil {
					return err
				}
				for range 3 {
					if _, err := d.call("c"+names[i], root, "get_screenshot", map[string]any{"filePath": path}); err != nil {
						return err
					}
				}
				return nil
			}()
		}()
	}
	for range roots {
		if err := <-errc; err != nil {
			t.Fatal(err)
		}
	}
	for i, root := range roots {
		other := names[1-i]
		for _, tool := range []string{"list_designs", "get_app_state"} {
			raw, _ := json.Marshal(d.mustCall(t, "c"+names[i], root, tool, map[string]any{}))
			if !strings.Contains(string(raw), names[i]+".ble") && tool == "list_designs" {
				t.Errorf("%s of %s misses its own design: %s", tool, names[i], raw)
			}
			if strings.Contains(string(raw), other) {
				t.Errorf("%s of %s shows %s's design: %s", tool, names[i], other, raw)
			}
		}
	}
}

func TestRequestWithoutRootIsRefused(t *testing.T) {
	d := startDaemon(t)
	_, err := d.call("c", "", "list_designs", map[string]any{})
	if err == nil || !strings.HasPrefix(err.Error(), "Blueline is not running. Open Blueline with this project, then retry.") {
		t.Errorf("no root: %v", err)
	}
	if _, err := d.call("c", "relative/dir", "list_designs", map[string]any{}); err == nil || !strings.Contains(err.Error(), "relative/dir") {
		t.Errorf("relative root: %v", err)
	}
	missing := filepath.Join(shortDir(t), "gone")
	if _, err := d.call("c", missing, "list_designs", map[string]any{}); err == nil || !strings.Contains(err.Error(), missing) {
		t.Errorf("missing root: %v", err)
	}
}

func TestSecondRunLeavesTheOwnerAlone(t *testing.T) {
	d := startDaemon(t)
	before, err := os.Stat(d.sock)
	if err != nil {
		t.Fatal(err)
	}
	if err := Run(testAPIAddr); err != nil {
		t.Fatalf("second Run: %v", err)
	}
	after, err := os.Stat(d.sock)
	if err != nil || !os.SameFile(before, after) {
		t.Errorf("the owner's socket changed: %v", err)
	}
	if st, err := toolbus.QueryStatus(context.Background(), d.sock); err != nil || st.Owner != toolbus.OwnerDaemon {
		t.Errorf("status = %+v, %v", st, err)
	}
}

func TestTwoClientsShareOneSession(t *testing.T) {
	d := startDaemon(t)
	root := newProject(t)
	path := d.createDesign(t, root, "shared")
	d.execute(t, "a", root, path, `doc.create("frame", {name: "from-a", width: 10, height: 10})`)
	d.execute(t, "b", root, path, `doc.create("frame", {name: "from-b", width: 10, height: 10})`)
	d.mustCall(t, "a", root, "save", map[string]any{"filePath": path})
	d.mustCall(t, "b", root, "get_style", map[string]any{"filePath": path})
	got := readFile(t, path)
	if !strings.Contains(got, "from-a") || !strings.Contains(got, "from-b") {
		t.Errorf("the saved design lacks an edit: %s", got)
	}
}

func TestClientsKeepTheirOwnHelpers(t *testing.T) {
	d := startDaemon(t)
	root := newProject(t)
	path := d.createDesign(t, root, "helpers")
	for client, value := range map[string]int{"a": 11, "b": 22} {
		d.mustCall(t, client, root, "define_helpers", map[string]any{"name": "pick", "source": fmt.Sprintf("function pick() { return %d; }", value)})
	}
	for client, want := range map[string]float64{"a": 11, "b": 22} {
		out := d.execute(t, client, root, path, "pick()")
		if out["result"] != want {
			t.Errorf("client %s: pick() = %v, want %v", client, out["result"], want)
		}
	}
}

func TestLeavingSavesUnsavedEdits(t *testing.T) {
	for _, how := range []string{"release", "idle"} {
		t.Run(how, func(t *testing.T) {
			if how == "idle" {
				old := idleTimeout
				idleTimeout = 400 * time.Millisecond
				t.Cleanup(func() { idleTimeout = old })
			}
			d := startDaemon(t)
			root := newProject(t)
			path := d.createDesign(t, root, "edited")
			d.execute(t, "a", root, path, `doc.create("frame", {name: "unsaved-edit", width: 10, height: 10})`)
			idle := dialSock(t, d.sock)
			if how == "release" {
				if err := d.release(t); err != nil {
					t.Fatalf("release: %v", err)
				}
			}
			d.waitLeft(t)
			if !strings.Contains(readFile(t, path), "unsaved-edit") {
				t.Error("the unsaved edit was not saved")
			}
			if _, err := os.Stat(d.sock); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("the socket file remains: %v", err)
			}
			if _, err := toolbus.QueryStatus(context.Background(), d.sock); !errors.As(err, new(*toolbus.DialError)) {
				t.Errorf("the socket still answers: %v", err)
			}
			if toolbus.LockHeld(d.sock) {
				t.Error("the lock is still held")
			}
			if !retried(t, idle) {
				t.Error("a request that arrived while leaving was not told to retry")
			}
		})
	}
}

func TestLeavingSavesWhatItCanWhenOneDesignFails(t *testing.T) {
	d := startDaemon(t)
	root := newProject(t)
	bad := d.createDesign(t, root, "bad")
	good := d.createDesign(t, root, "good")
	d.execute(t, "a", root, bad, `doc.create("frame", {name: "bad-edit", width: 10, height: 10})`)
	d.execute(t, "a", root, good, `doc.create("frame", {name: "good-edit", width: 10, height: 10})`)
	if err := os.Remove(bad); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(bad, 0o755); err != nil { // a folder where the file belongs: it cannot be written
		t.Fatal(err)
	}
	err := d.release(t)
	if err == nil || !strings.Contains(err.Error(), "bad.ble") {
		t.Errorf("release error = %v, want the failed design", err)
	}
	d.waitLeft(t)
	if !strings.Contains(readFile(t, good), "good-edit") {
		t.Error("the writable design was not saved")
	}
}

func TestLeavingKeepsTheContentOfAReplacedFile(t *testing.T) {
	d := startDaemon(t)
	root := newProject(t)
	path := d.createDesign(t, root, "replaced")
	d.execute(t, "a", root, path, `doc.create("frame", {name: "lost-edit", width: 10, height: 10})`)
	outside := `{"version":"1","children":[{"type":"frame","id":"outside","name":"outside-content","width":5,"height":5}]}`
	if err := os.WriteFile(path, []byte(outside), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := d.release(t); err != nil {
		t.Fatalf("release: %v", err)
	}
	d.waitLeft(t)
	got := readFile(t, path)
	if !strings.Contains(got, "outside-content") || strings.Contains(got, "lost-edit") {
		t.Errorf("the file = %s", got)
	}
}

func TestLeavingAfterTheSocketWasTakenSavesNothing(t *testing.T) {
	old := idleTimeout
	idleTimeout = time.Second
	t.Cleanup(func() { idleTimeout = old })
	d := startDaemon(t)
	root := newProject(t)
	path := d.createDesign(t, root, "taken")
	before := readFile(t, path)
	d.execute(t, "a", root, path, `doc.create("frame", {name: "stale-edit", width: 10, height: 10})`)
	if err := os.Remove(d.sock); err != nil {
		t.Fatal(err)
	}
	other, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", d.sock)
	if err != nil {
		t.Fatal(err)
	}
	other.(*net.UnixListener).SetUnlinkOnClose(false)
	defer func() { _ = other.Close() }()

	d.waitLeft(t)
	if got := readFile(t, path); got != before {
		t.Errorf("the design was saved over the other owner's work: %s", got)
	}
	if _, err := os.Stat(d.sock); err != nil {
		t.Errorf("the other socket is gone: %v", err)
	}
}

func dialSock(t *testing.T, sock string) net.Conn {
	t.Helper()
	conn, err := (&net.Dialer{}).DialContext(context.Background(), "unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

// retried sends a tool request on conn and reports whether the reply says to
// find the owner again.
func retried(t *testing.T, conn net.Conn) bool {
	t.Helper()
	frame := `{"type":"tool_request","data":{"client_id":"late","project_root":"/","request_id":1,"name":"list_designs","payload":{}}}` + "\n"
	if _, err := conn.Write([]byte(frame)); err != nil {
		t.Fatal(err)
	}
	var reply struct {
		Data struct {
			Retry bool `json:"retry"`
		} `json:"data"`
	}
	if err := json.NewDecoder(conn).Decode(&reply); err != nil {
		t.Fatal(err)
	}
	return reply.Data.Retry
}

func TestTheExtensionAPIRunsWhileTheDaemonOwnsTheSocket(t *testing.T) {
	free, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := free.Addr().String()
	_ = free.Close()
	d := startDaemonAt(t, addr)
	// The API starts after the daemon claims the socket, which is all
	// startDaemonAt waits for.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if poll.Until(ctx, 10*time.Millisecond, func() bool {
		conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
		if err != nil {
			return false
		}
		_ = conn.Close()
		return true
	}) != nil {
		t.Fatal("the API never listened")
	}
	if err := d.release(t); err != nil {
		t.Fatal(err)
	}
	d.waitLeft(t)
	if conn, err := (&net.Dialer{}).DialContext(context.Background(), "tcp", addr); err == nil {
		_ = conn.Close()
		t.Fatal("API still listening after the daemon left")
	}
}

func TestATakenExtensionPortLeavesTheDaemonRunning(t *testing.T) {
	taken, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = taken.Close() }()
	d := startDaemonAt(t, taken.Addr().String())
	d.mustCall(t, "c", newProject(t), "list_designs", map[string]any{})
}
