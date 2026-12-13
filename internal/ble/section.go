package ble

// section.go: sections, the titled outlines that group top-level layers on the
// canvas. A section is a top-level node of type "section": its name is its
// title and its blueline.members lists the ids of the top-level layers in it,
// which stay top-level. Layout leaves sections out, so nothing that draws or
// exports a design sees them. A section's x, y, width and height are fitted to
// its members after every edit and on load; an empty section keeps its box.

import (
	"maps"
	"math"
	"slices"
)

// SectionType is the node type of a section.
const SectionType = "section"

// SectionPadding is how far a section's box extends past its members' bounds
// on every side.
const SectionPadding = 80.0

// The size of an empty section that states none.
const (
	SectionDefaultWidth  = 800.0
	SectionDefaultHeight = 600.0
)

// Sections returns the document's sections, in order.
func (d *Document) Sections() []*Node {
	var out []*Node
	for _, n := range d.Children {
		if n.Type == SectionType {
			out = append(out, n)
		}
	}
	return out
}

// Section returns the section with id, or nil.
func (d *Document) Section(id string) *Node {
	for _, n := range d.Children {
		if n.ID == id && n.Type == SectionType {
			return n
		}
	}
	return nil
}

// SectionMembers returns the ids of the layers in a section.
func (n *Node) SectionMembers() []string {
	data, _ := n.Value("blueline").(map[string]any)
	list, _ := data["members"].([]any)
	var ids []string
	for _, v := range list {
		if id, ok := v.(string); ok {
			ids = append(ids, id)
		}
	}
	return ids
}

func (n *Node) setSectionMembers(ids []string) {
	data, _ := n.Value("blueline").(map[string]any)
	data = maps.Clone(data)
	if data == nil {
		data = map[string]any{}
	}
	delete(data, "members")
	if len(ids) > 0 {
		list := make([]any, len(ids))
		for i, id := range ids {
			list[i] = id
		}
		data["members"] = list
	}
	if len(data) == 0 {
		n.Set("blueline", nil)
		return
	}
	n.Set("blueline", data)
}

// SectionBox is a section's box on the canvas.
func (n *Node) SectionBox() Rect {
	return Rect{X: n.NumOr("x", 0), Y: n.NumOr("y", 0), W: n.NumOr("width", 0), H: n.NumOr("height", 0)}
}

// SetLayerSection makes section the only one holding the layer with id; a nil
// section takes the layer out of every section. It is meant to run inside an
// edit.
func (d *Document) SetLayerSection(id string, section *Node) {
	for _, s := range d.Sections() {
		members := s.SectionMembers()
		has := slices.Contains(members, id)
		switch {
		case s == section && !has:
			s.setSectionMembers(append(members, id))
		case s != section && has:
			s.setSectionMembers(slices.DeleteFunc(members, func(m string) bool { return m == id }))
		}
	}
}

// FitSections drops the members that are not top-level layers or already
// belong to an earlier section, and fits each section around the rest. A nil
// measurer estimates text extents.
//
// A script member without literal sizes is run to be laid out; scripts bound
// their own run time, so loading takes no context for it.
//
//nolint:contextcheck,nolintlint // contextcheck reads this to skip the function, so nolintlint sees it as unused
func (d *Document) FitSections(meas Measurer) { d.fitSections(meas, nil) }

// fitSections is FitSections for an edit that changed only the top-level
// layers in edited, or anything when edited is nil: it measures again only
// the sections that hold one of them, are one of them or lost a member.
func (d *Document) fitSections(meas Measurer, edited map[*Node]bool) {
	sections := d.Sections()
	if len(sections) == 0 {
		return
	}
	if meas == nil {
		meas = EstimateMeasurer{}
	}
	ctx := &layoutCtx{d: d, meas: meas, themes: d.NewThemeCache(), boxes: map[*Expanded]Rect{}, naturals: map[*Expanded]Rect{}, heights: map[sizedNode]float64{}}
	free := make(map[string]*Node, len(d.Children))
	for _, n := range d.Children {
		if n.Type != SectionType {
			free[n.ID] = n
		}
	}
	for _, s := range sections {
		members := s.SectionMembers()
		var kept []string
		var layers []*Node
		for _, id := range members {
			if n, ok := free[id]; ok {
				delete(free, id)
				kept = append(kept, id)
				layers = append(layers, n)
			}
		}
		if edited != nil && !edited[s] && len(kept) == len(members) && !slices.ContainsFunc(layers, func(n *Node) bool { return edited[n] }) {
			continue
		}
		kept = kept[:0]
		var bounds Rect
		for _, n := range layers {
			id := n.ID
			box, ok := ctx.layerBox(n)
			if !ok {
				continue
			}
			if len(kept) == 0 {
				bounds = box
			} else {
				bounds = bounds.Union(box)
			}
			kept = append(kept, id)
		}
		if !slices.Equal(kept, members) {
			s.setSectionMembers(kept)
		}
		if len(kept) == 0 {
			if box := s.SectionBox(); box.W <= 0 || box.H <= 0 {
				s.Set("width", SectionDefaultWidth)
				s.Set("height", SectionDefaultHeight)
			}
			continue
		}
		x := math.Floor(bounds.X - SectionPadding)
		y := math.Floor(bounds.Y - SectionPadding)
		s.setNum("x", x)
		s.setNum("y", y)
		s.setNum("width", math.Ceil(bounds.X+bounds.W+SectionPadding)-x)
		s.setNum("height", math.Ceil(bounds.Y+bounds.H+SectionPadding)-y)
	}
}

// setNum writes a number property only when it differs, so that fitting a
// section that already fits changes nothing.
func (n *Node) setNum(key string, v float64) {
	if got, ok := n.Num(key); !ok || got != v {
		n.Set(key, v)
	}
}

// layerBox is the box layout gives the top-level layer n.
func (ctx *layoutCtx) layerBox(n *Node) (Rect, bool) {
	// A layer with literal sizes, as most screens have, needs no layout.
	if w, ok := n.Num("width"); ok {
		if h, ok := n.Num("height"); ok {
			return Rect{X: n.NumOr("x", 0), Y: n.NumOr("y", 0), W: w, H: h}, true
		}
	}
	e := ctx.expand(n)
	if e == nil {
		return Rect{}, false
	}
	w, h := ctx.resolveSize(e, ctx.themes.At(e), -1, -1)
	return Rect{X: e.Node.NumOr("x", 0), Y: e.Node.NumOr("y", 0), W: w, H: h}, true
}
