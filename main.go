package main

// main.go wires the pen document engine to mygo's document system:
// .pen files open in native editor windows with autosave, recovery,
// file watching and the standard File/Edit menus.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	settingsbbolt "mygo-framework/settings/bbolt"
)

var docs *mygo.Documents[*Document]

func run() error {
	loadPrefs()
	mygo.Theme.SetSource(mygo.ThemeSource(appPrefs.Appearance))
	migrateLegacyStore()

	docs = mygo.NewDocuments[*Document](mygo.DocumentsOptions[*Document]{
		Types: []mygo.DocumentType{
			{Name: "Pen Document", Extensions: []string{"pen"}},
		},
		New: func() *Document { return NewDocument() },
		Read: func(r io.Reader) (*Document, error) {
			return Parse(r, "")
		},
		Write: func(w io.Writer, d *Document) error {
			return d.Write(w)
		},
		Snapshot: func(d *Document) *Document { return d.Clone() },
		// Equal makes undoing back to the saved text clear the dirty
		// state: serialized .pen output is deterministic.
		Equal: func(a, b *Document) bool {
			var ba, bb bytes.Buffer
			if a != nil {
				_ = a.Write(&ba)
			}
			if b != nil {
				_ = b.Write(&bb)
			}
			return bytes.Equal(ba.Bytes(), bb.Bytes())
		},
		Window:   makeWindow,
		Autosave: mygo.AutosaveInPlace,
		// The dashboard is the launch surface, not an empty document.
		NoUntitled: true,
	})

	mygo.App.SetName("Penpoc")

	items := []*mygo.MenuItem{}
	if runtime.GOOS == "darwin" {
		items = append(items, &mygo.MenuItem{Role: mygo.RoleAppMenu})
	}
	items = append(items,
		&mygo.MenuItem{Role: mygo.RoleFileMenu},
		&mygo.MenuItem{Role: mygo.RoleEditMenu},
		&mygo.MenuItem{Label: "Window", Submenu: []*mygo.MenuItem{
			{Label: "Dashboard", Accelerator: "CmdOrCtrl+Shift+D",
				Click: func(*mygo.MenuItem, *mygo.Window) { openDashboard() }},
			{Type: mygo.MenuItemSeparator},
			{Role: mygo.RoleMinimize}, {Role: mygo.RoleZoom}, {Role: mygo.RoleClose},
		}},
	)
	mygo.App.SetMenu(mygo.NewMenu(items))

	// MCP-02: the tool bus serves every open document's session on the
	// app socket, filePath-keyed like the reference pencil-<app>.sock.
	home, _ := os.UserHomeDir()
	sock := filepath.Join(home, ".penpoc", "socket", "penpoc.sock")
	appTools.dispatch = mygo.RunOnMain
	serveToolSocket(appTools, sock)

	mygo.App.WhenReady(openDashboard)
	return mygo.App.Run()
}

// appTools routes MCP tool calls to open document sessions.
var appTools = &toolHost{sessions: map[string]*session{}}

// makeWindow builds the editor window for one document.
func makeWindow(doc *mygo.Document[*Document]) *mygo.Window {
	app := &editorApp{doc: doc}
	app.sess = openSession(doc)
	registeredPath := doc.Path()
	appTools.registerSession("", registeredPath, app.sess)
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:     "Penpoc",
		Width:     1440,
		Height:    900,
		MinWidth:  960,
		MinHeight: 620,
		Content: ui.View(func(c *ui.Context) {
			app.view(c)
		}),
	})
	app.win = w
	app.startNavigation()
	app.refreshAgentProviders()
	off := doc.OnStateChange(func(st mygo.DocumentState) {
		if registeredPath != st.Path {
			appTools.registerSession(registeredPath, st.Path, app.sess)
			registeredPath = st.Path
		}
	})
	w.OnClosed(func() {
		off()
		app.nav.close()
		app.cancelAgent()
		appTools.unregisterSession(registeredPath, app.sess)
	})
	// FILE-01: drop .pen files on an editor window to open them (an
	// already-open file is focused, not opened twice).
	w.OnFileDrop(func(e *mygo.FileDropEvent) {
		for _, p := range e.Paths {
			ext := strings.ToLower(filepath.Ext(p))
			switch ext {
			case ".pen":
				if _, err := docs.Open(p); err != nil {
					reportError(err)
				} else {
					addRecent(p)
				}
			case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".svg":
				if app.sess != nil {
					app.sess.importPath(p)
				}
			}
		}
	})
	return w
}

func itoa(v int) string { return strconv.Itoa(v) }

// readBboltSetting reads one raw value from a mygo-framework bbolt
// settings store.
func readBboltSetting(dbPath, key string) ([]byte, error) {
	store, err := settingsbbolt.Open(dbPath)
	if err != nil {
		return nil, err
	}
	defer store.Close()
	raw, ok, err := store.Read(context.Background(), key)
	if err != nil || !ok {
		return nil, err
	}
	return raw, nil
}

var _ = fmt.Sprintf

func main() {
	// CLI-01: headless subcommands run before any GUI startup.
	if handled, code := runCLI(os.Args[1:]); handled {
		os.Exit(code)
	}
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// ---------- DOC-04: migrate the bbolt prototype store ----------

// legacyDoc mirrors the flat prototype document stored in bbolt.
type legacyDoc struct {
	Layers     []legacyLayer
	Components []legacyLayer
	Next       int
}

type legacyLayer struct {
	ID         int
	Name       string
	X, Y, W, H float64
	Style      struct {
		Text string
		Blue bool
	}
	Component int
	Override  bool
	Hidden    bool
}

// migrateV1 converts a serialized prototype document into a .pen
// document: layers become framed cards with text children, component
// masters become reusable frames, and instances become refs with
// descendant text overrides.
func migrateV1(raw []byte) (*Document, error) {
	var old legacyDoc
	if err := json.Unmarshal(raw, &old); err != nil {
		return nil, err
	}
	if old.Layers == nil && old.Components == nil {
		return nil, errors.New("not a v1 document")
	}
	d := NewDocument()
	d.SetDir("")
	masters := map[int]string{}
	var err error
	add := func(parent *Node, n *Node) {
		if err == nil {
			d.AddChild(parent, n)
		}
	}
	for _, c := range old.Components {
		masters[c.ID] = "component-" + itoa(c.ID)
	}
	for _, c := range old.Components {
		n := cardNode(d, c, masters[c.ID])
		n.Set("reusable", true)
		add(nil, n)
	}
	for _, l := range old.Layers {
		var n *Node
		if l.Component != 0 {
			if mid, ok := masters[l.Component]; ok {
				n = &Node{Type: "ref", ID: d.newID("ref"), Props: map[string]any{
					"ref": mid, "x": l.X, "y": l.Y, "width": l.W, "height": l.H,
				}}
				if l.Override && l.Style.Text != "" {
					n.Set("descendants", map[string]any{
						masters[l.Component] + "-text": map[string]any{"content": l.Style.Text},
					})
				}
				if l.Hidden {
					n.Set("enabled", false)
				}
				add(nil, n)
				continue
			}
		}
		n = cardNode(d, legacyLayer(l), "")
		add(nil, n)
	}
	return d, nil
}

// cardNode builds the framed card a prototype layer rendered as: a
// rounded filled frame holding centered text.
func cardNode(d *Document, l legacyLayer, id string) *Node {
	if id == "" {
		id = d.newID("frame")
	}
	fill := "#FFFFFF"
	ink := "#202430"
	if l.Style.Blue {
		fill = "#5646E5"
		ink = "#FFFFFF"
	}
	name := l.Name
	if name == "" {
		name = "Card"
	}
	f := &Node{Type: "frame", ID: id, Props: map[string]any{
		"name": name, "x": l.X, "y": l.Y, "width": l.W, "height": l.H,
		"fill": fill, "cornerRadius": 10.0,
	}}
	if l.Hidden {
		f.Set("enabled", false)
	}
	if l.Style.Text != "" {
		t := &Node{Type: "text", ID: id + "-text", Props: map[string]any{
			"content": l.Style.Text, "fontSize": 18.0, "fill": ink,
			"x": 16.0, "y": 24.0, "width": "fit", "height": "fit",
		}}
		f.Children = append(f.Children, t)
	}
	return f
}

// migrateLegacyStore imports the prototype's bbolt document once,
// writing it to a .pen file beside the store and leaving a backup.
func migrateLegacyStore() {
	dir, err := os.UserConfigDir()
	if err != nil {
		return
	}
	dbPath := filepath.Join(dir, "penpoc", "document.db")
	raw, err := readBboltSetting(dbPath, "document")
	if err != nil || len(raw) == 0 {
		return
	}
	if !bytes.Contains(raw, []byte(`"layers"`)) && !bytes.Contains(raw, []byte(`"Layers"`)) {
		return // already new format or empty
	}
	doc, err := migrateV1(raw)
	if err != nil {
		return
	}
	out := filepath.Join(dir, "penpoc", "migrated.pen")
	if err := os.MkdirAll(filepath.Dir(out), 0700); err != nil {
		return
	}
	f, err := os.Create(out)
	if err != nil {
		return
	}
	defer f.Close()
	_ = doc.Write(f)
	_ = os.WriteFile(dbPath+".v1-backup", raw, 0600)
}
