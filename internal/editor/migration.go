package editor

// migration.go preserves documents from the original bbolt prototype.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	settingsbbolt "mygo-framework/settings/bbolt"

	"penpoc/internal/pen"
)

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
func migrateV1(raw []byte) (*pen.Document, error) {
	var old legacyDoc
	if err := json.Unmarshal(raw, &old); err != nil {
		return nil, err
	}
	if old.Layers == nil && old.Components == nil {
		return nil, errors.New("not a v1 document")
	}
	d := pen.NewDocument()
	d.SetDir("")
	masters := map[int]string{}
	var err error
	add := func(parent *pen.Node, n *pen.Node) {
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
		var n *pen.Node
		if l.Component != 0 {
			if mid, ok := masters[l.Component]; ok {
				n = &pen.Node{Type: "ref", ID: d.NewID("ref"), Props: map[string]any{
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
func cardNode(d *pen.Document, l legacyLayer, id string) *pen.Node {
	if id == "" {
		id = d.NewID("frame")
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
	f := &pen.Node{Type: "frame", ID: id, Props: map[string]any{
		"name": name, "x": l.X, "y": l.Y, "width": l.W, "height": l.H,
		"fill": fill, "cornerRadius": 10.0,
	}}
	if l.Hidden {
		f.Set("enabled", false)
	}
	if l.Style.Text != "" {
		t := &pen.Node{Type: "text", ID: id + "-text", Props: map[string]any{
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
