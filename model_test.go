package main

import (
	"context"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/theme"
	"mygo-framework/settings"
	store "mygo-framework/settings/bbolt"
	"path/filepath"
	"testing"
)

func TestComponents(t *testing.T) {
	d := initial()
	d.component(2)
	id := d.instance(d.Components[0].ID)
	d.Components[0].Style.Text = "Updated master"
	l := d.Layers[len(d.Layers)-1]
	if l.ID != id || d.resolved(l).Text != "Updated master" {
		t.Fatal("instance did not inherit master")
	}
	l.Override = true
	l.Style.Text = "Override"
	if d.resolved(l).Text != "Override" || d.resolved(d.Layers[1]).Text != "Updated master" {
		t.Fatal("override leaked")
	}
	if err := d.validate(); err != nil {
		t.Fatal(err)
	}
	d.Layers[0].Component = 999
	if d.validate() == nil {
		t.Fatal("accepted dangling component")
	}
}
func TestCanvasInteraction(t *testing.T) {
	a := &editor{doc: initial(), zoom: 1}
	a.input(ui.InputEvent{Kind: ui.InputPointerDown, X: 150, Y: 150})
	a.input(ui.InputEvent{Kind: ui.InputPointerMove, X: 170, Y: 180})
	a.input(ui.InputEvent{Kind: ui.InputPointerUp})
	if a.selected != 1 || a.doc.Layers[0].X != 120 || a.doc.Layers[0].Y != 130 {
		t.Fatal("drag failed")
	}
	a.input(ui.InputEvent{Kind: ui.InputPointerDown, X: 479, Y: 349})
	a.input(ui.InputEvent{Kind: ui.InputPointerMove, X: 499, Y: 369})
	a.input(ui.InputEvent{Kind: ui.InputPointerUp})
	if a.doc.Layers[0].W != 380 || a.doc.Layers[0].H != 240 {
		t.Fatal("resize failed")
	}
	x := (float32(200) - a.px) / a.zoom
	a.input(ui.InputEvent{Kind: ui.InputScroll, X: 200, Y: 200, DY: -100})
	if delta := (float32(200)-a.px)/a.zoom - x; delta > .001 || delta < -.001 {
		t.Fatal("zoom moved anchor")
	}
}
func TestAddFromView(t *testing.T) {
	a := &editor{doc: initial(), zoom: 1}
	tt := ui.NewTester(func(c *ui.Context) { theme.Apply(c); a.view(c) }, 1280, 800)
	if err := tt.Click("Add rectangle"); err != nil {
		t.Fatal(err)
	}
	if len(a.doc.Layers) != 3 || a.selected != 3 {
		t.Fatal("add action failed")
	}
}

func TestPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "document.db")
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	values, err := settings.New(db, documentKey)
	if err != nil {
		t.Fatal(err)
	}
	d := initial()
	d.component(2)
	d.instance(d.Components[0].ID)
	if err = settings.Set(context.Background(), values, documentKey, d); err != nil {
		t.Fatal(err)
	}
	bad := d
	bad.Next = 1
	if err = settings.Set(context.Background(), values, documentKey, bad); err == nil {
		t.Fatal("saved invalid document")
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	values, err = settings.New(db, documentKey)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := settings.Get(context.Background(), values, documentKey)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Layers) != 3 || len(loaded.Components) != 1 || loaded.Next != d.Next {
		t.Fatal("document not preserved")
	}
}
