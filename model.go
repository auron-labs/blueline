package main

import (
	"errors"
	"fmt"
	"math"
)

// shortcut: instances override the whole style; use per-property overrides when adding richer components.
type Style struct {
	Text string
	Blue bool
}
type Layer struct {
	ID         int
	Name       string
	X, Y, W, H float64
	Style      Style
	Component  int
	Override   bool
	Hidden     bool
}
type Document struct {
	Layers     []Layer
	Components []Layer
	Next       int
}

func initial() Document {
	return Document{Layers: []Layer{
		{ID: 1, Name: "Welcome card", X: 100, Y: 100, W: 360, H: 220, Style: Style{Text: "Make room for bold ideas."}},
		{ID: 2, Name: "Primary button", X: 130, Y: 350, W: 200, H: 56, Style: Style{Text: "Start creating", Blue: true}},
	}, Next: 3}
}
func (d Document) validate() error {
	if d.Next < 1 || len(d.Layers)+len(d.Components) > 10000 {
		return errors.New("invalid document size or sequence")
	}
	ids := map[int]bool{}
	for _, list := range [][]Layer{d.Components, d.Layers} {
		for _, l := range list {
			if l.ID < 1 || l.ID >= d.Next || ids[l.ID] {
				return errors.New("invalid or duplicate layer ID")
			}
			ids[l.ID] = true
			for _, v := range []float64{l.X, l.Y, l.W, l.H} {
				if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > 100000 {
					return errors.New("invalid geometry")
				}
			}
			if l.W < 16 || l.H < 16 {
				return errors.New("layer too small")
			}
			if l.Component != 0 {
				found := false
				for _, c := range d.Components {
					if c.ID == l.Component {
						found = true
					}
				}
				if !found {
					return fmt.Errorf("missing component %d", l.Component)
				}
			}
		}
	}
	return nil
}
func (d *Document) resolved(l Layer) Style {
	if !l.Override {
		for _, c := range d.Components {
			if c.ID == l.Component {
				return c.Style
			}
		}
	}
	return l.Style
}
func (d *Document) add() int {
	id := d.Next
	d.Next++
	d.Layers = append(d.Layers, Layer{ID: id, Name: "Rectangle", X: 160, Y: 160, W: 240, H: 100, Style: Style{Text: "New idea"}})
	return id
}
func (d *Document) component(id int) {
	for i := range d.Layers {
		l := &d.Layers[i]
		if l.ID == id && l.Component == 0 {
			c := *l
			c.ID = d.Next
			d.Next++
			c.Component = 0
			c.Override = false
			d.Components = append(d.Components, c)
			l.Component = c.ID
			return
		}
	}
}
func (d *Document) instance(id int) int {
	for _, c := range d.Components {
		if c.ID == id {
			c.Component = id
			c.ID = d.Next
			d.Next++
			c.X += 40
			c.Y += 40
			d.Layers = append(d.Layers, c)
			return c.ID
		}
	}
	return 0
}
