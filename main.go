package main

import (
	"context"
	"fmt"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/shells/plain"
	"github.com/oneo-me/onevra/source/theme"
	"log"
	"math"
	"mygo-framework/settings"
	store "mygo-framework/settings/bbolt"
	"os"
	"path/filepath"
)

var documentKey = settings.NewKey("document", initial(), func(d Document) error { return d.validate() })

type editor struct {
	doc               Document
	selected          int
	zoom, px, py      float32
	down, pan, resize bool
	lx, ly            float32
	status            string
	values            *settings.Values
}

func (a *editor) selectedLayer() *Layer {
	for i := range a.doc.Layers {
		if a.doc.Layers[i].ID == a.selected {
			return &a.doc.Layers[i]
		}
	}
	return nil
}
func button(c *ui.Context, label string, fn func()) {
	components.Button(c, label, components.ButtonSecondary).OnClick(fn)
}
func (a *editor) save() error {
	err := settings.Set(context.Background(), a.values, documentKey, a.doc)
	if err != nil {
		a.status = err.Error()
	} else {
		a.status = "Saved locally"
	}
	return err
}
func (a *editor) view(c *ui.Context) {
	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Padding(12).Gap(10).Children(func() {
			components.Text(c, "P / PENPOC").Bold()
			components.Text(c, "Untitled · Canvas study")
			ui.Spacer(c).Grow(1)
			button(c, "Add rectangle", func() { a.selected = a.doc.add() })
			button(c, "Save", func() { _ = a.save() })
			button(c, "−", func() { a.zoom = max(.2, a.zoom/1.2) })
			components.Text(c, fmt.Sprintf("%.0f%%", a.zoom*100))
			button(c, "+", func() { a.zoom = min(4, a.zoom*1.2) })
			button(c, "Reset view", func() { a.zoom = 1; a.px = 0; a.py = 0 })
		})
		ui.Row(c).Grow(1).Children(func() {
			ui.Scroll(c).Width(220).FillHeight().Padding(16).Gap(10).Children(func() {
				components.Text(c, "LAYERS").Bold()
				for _, l := range a.doc.Layers {
					label := l.Name
					if l.ID == a.selected {
						label = "• " + label
					}
					button(c.Key(fmt.Sprint(l.ID)), label, func() { a.selected = l.ID })
				}
				components.Text(c, "COMPONENTS").Bold()
				for _, l := range a.doc.Components {
					button(c.Key(fmt.Sprint("component", l.ID)), "◇ "+l.Name, func() { a.selected = a.doc.instance(l.ID) })
				}
				components.Text(c, "Click a component to insert a linked instance.").Wrap()
			})
			ui.Column(c).Grow(1).FillHeight().Background(ui.RGB(231, 233, 238)).Clip().Draw(a.draw).HandleInput(a.input).Label("Design canvas: drag layers; drag empty space to pan; scroll to zoom")
			ui.Scroll(c).Width(250).FillHeight().Padding(16).Gap(12).Children(func() {
				components.Text(c, "DESIGN").Bold()
				if l := a.selectedLayer(); l != nil {
					components.Text(c, "Layer name")
					ui.TextInput(c.Key("name"), &l.Name).Label("Layer name")
					for _, n := range []struct {
						label string
						value *float64
						lo    float64
					}{{"X", &l.X, -100000}, {"Y", &l.Y, -100000}, {"Width", &l.W, 16}, {"Height", &l.H, 16}} {
						components.Text(c, n.label)
						components.NumberInput(c.Key(n.label), n.value, n.lo, 100000, 1).Label(n.label)
					}
					components.Checkbox(c, &l.Hidden, "Hide layer")
					if l.Component != 0 {
						components.Text(c, "◇ Linked component")
						components.Checkbox(c, &l.Override, "Override style")
					}
					if l.Component == 0 || l.Override {
						components.Text(c, "Text")
						ui.TextInput(c.Key("text"), &l.Style.Text).Label("Layer text")
						components.Checkbox(c, &l.Style.Blue, "Accent fill")
					}
					if l.Component == 0 {
						button(c, "Create component", func() { a.doc.component(a.selected) })
					}
					for i := range a.doc.Components {
						if a.doc.Components[i].ID == l.Component {
							m := &a.doc.Components[i]
							components.Text(c, "Component master text")
							ui.TextInput(c.Key("master"), &m.Style.Text).Label("Component master text")
							components.Checkbox(c, &m.Style.Blue, "Master accent fill")
						}
					}
					button(c, "Delete layer", func() {
						for i, l := range a.doc.Layers {
							if l.ID == a.selected {
								a.doc.Layers = append(a.doc.Layers[:i], a.doc.Layers[i+1:]...)
								break
							}
						}
						a.selected = 0
					})
				} else {
					components.Text(c, "Select a layer to edit its properties.").Wrap()
				}
			})
		})
		ui.Row(c).Padding(10).Gap(20).Children(func() {
			components.Text(c, "Drag to move · Corner to resize · Empty canvas to pan · Scroll to zoom")
			components.Text(c, a.status)
		})
	})
}
func (a *editor) draw(p *ui.Painter, r ui.Rect) {
	p.Clip(r, 0, func() {
		for x := float32(math.Mod(float64(a.px), 24)); x < r.W; x += 24 {
			for y := float32(math.Mod(float64(a.py), 24)); y < r.H; y += 24 {
				p.Fill(ui.Rect{X: r.X + x, Y: r.Y + y, W: 2, H: 2}, ui.RGB(200, 204, 214), 1)
			}
		}
		for _, l := range a.doc.Layers {
			if l.Hidden {
				continue
			}
			box := ui.Rect{X: r.X + a.px + float32(l.X)*a.zoom, Y: r.Y + a.py + float32(l.Y)*a.zoom, W: float32(l.W) * a.zoom, H: float32(l.H) * a.zoom}
			s := a.doc.resolved(l)
			fill, ink := ui.RGB(255, 255, 255), ui.RGB(32, 36, 48)
			if s.Blue {
				fill = ui.RGB(86, 70, 229)
				ink = ui.RGB(255, 255, 255)
			}
			p.Fill(box, fill, 10*a.zoom)
			p.Clip(box, 10*a.zoom, func() { p.Text(box.X+16*a.zoom, box.Y+24*a.zoom, s.Text, 18*a.zoom, ink) })
			if l.ID == a.selected {
				p.Stroke(box, ui.RGB(112, 74, 240), 10*a.zoom, 2)
				p.Fill(ui.Rect{X: box.X + box.W - 8, Y: box.Y + box.H - 8, W: 8, H: 8}, ui.RGB(112, 74, 240), 0)
			}
		}
	})
}
func (a *editor) input(e ui.InputEvent) bool {
	switch e.Kind {
	case ui.InputScroll:
		z := max(float32(.2), min(float32(4), a.zoom*float32(math.Exp(float64(-e.DY)*.002))))
		a.px = e.X - (e.X-a.px)*z/a.zoom
		a.py = e.Y - (e.Y-a.py)*z/a.zoom
		a.zoom = z
		return true
	case ui.InputPointerDown:
		if e.Button != 0 {
			return false
		}
		a.down = true
		a.lx = e.X
		a.ly = e.Y
		a.pan = true
		a.resize = false
		a.selected = 0
		x, y := float64((e.X-a.px)/a.zoom), float64((e.Y-a.py)/a.zoom)
		for i := len(a.doc.Layers) - 1; i >= 0; i-- {
			l := a.doc.Layers[i]
			if !l.Hidden && x >= l.X && y >= l.Y && x <= l.X+l.W && y <= l.Y+l.H {
				a.selected = l.ID
				a.pan = false
				a.resize = (l.X+l.W-x)*float64(a.zoom) < 12 && (l.Y+l.H-y)*float64(a.zoom) < 12
				break
			}
		}
		return true
	case ui.InputPointerMove:
		if !a.down {
			return false
		}
		dx, dy := e.X-a.lx, e.Y-a.ly
		a.lx = e.X
		a.ly = e.Y
		if a.pan {
			a.px += dx
			a.py += dy
		} else if l := a.selectedLayer(); l != nil {
			if a.resize {
				l.W = max(16, min(100000, l.W+float64(dx/a.zoom)))
				l.H = max(16, min(100000, l.H+float64(dy/a.zoom)))
			} else {
				l.X = max(-100000, min(100000, l.X+float64(dx/a.zoom)))
				l.Y = max(-100000, min(100000, l.Y+float64(dy/a.zoom)))
			}
		}
		return true
	case ui.InputPointerUp:
		a.down = false
		return true
	}
	return false
}
func run() error {
	dir, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	dir = filepath.Join(dir, "penpoc")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	db, err := store.Open(filepath.Join(dir, "document.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	values, err := settings.New(db, documentKey)
	if err != nil {
		return err
	}
	doc, err := settings.Get(context.Background(), values, documentKey)
	if err != nil {
		return err
	}
	a := &editor{doc: doc, zoom: 1, values: values, status: "Local workspace"}
	mygo.App.SetName("Penpoc")
	mygo.App.WhenReady(func() {
		shell := plain.NewShell(plain.ShellOptions{Title: "Penpoc — Canvas", Width: 1280, Height: 800, MinWidth: 1000, MinHeight: 650, Theme: theme.Onevra, Content: a.view})
		w := shell.Window()
		w.OnClose(func(e *mygo.CloseEvent) {
			if a.save() != nil {
				e.PreventDefault()
				w.Invalidate()
			}
		})
		w.OnClosed(func() { mygo.App.Quit() })
	})
	return mygo.App.Run()
}
func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
