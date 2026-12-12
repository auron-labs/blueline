package editor

// move_to_design.go moves the selected layers into another design of the
// project. They carry the components, tokens and imports they use, as a
// copy and paste between the designs would, and arrive at the top level of
// the other design, clear of its artwork.

import (
	"blueline/internal/ble"
	"blueline/internal/projects"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// moveDialog asks which design the selection moves to.
type moveDialog struct {
	open   bool
	target string // name of the chosen design
	err    string
}

// moveTargets are the project's other designs the selection can move to.
func (a *editorApp) moveTargets() []string {
	if a.doc == nil || a.space == nil {
		return nil
	}
	here := ble.CanonicalDocumentPath(a.doc.Path())
	var paths []string
	for _, design := range a.nav.designs {
		if design.Err == nil && ble.CanonicalDocumentPath(design.Path) != here {
			paths = append(paths, design.Path)
		}
	}
	return paths
}

func (a *editorApp) openMoveDialog() {
	a.moveTo = moveDialog{open: true}
	if targets := a.moveTargets(); len(targets) > 0 {
		a.moveTo.target = projects.ShortPath(targets[0])
	}
}

func (a *editorApp) moveDialogView() {
	d := &a.moveTo
	open := bound(func() bool { return d.open }, func(v bool) { d.open = v })
	components.Dialog(open, components.DialogOptions{Label: "Move to design"}, func(panel ui.Element) {
		observeChanges(panel)
		targets := a.moveTargets()
		names := make([]string, len(targets))
		for i, path := range targets {
			names[i] = projects.ShortPath(path)
		}
		count := len(a.cv.SelectionNodes())
		what := "The selected layer moves into the design you choose, which opens with it selected."
		if count > 1 {
			what = fmt.Sprintf("The %d selected layers move into the design you choose, which opens with them selected.", count)
		}
		target := bound(func() string { return d.target }, func(v string) { d.target = v })
		panel.Style(style.Width(420), style.Padding(28), style.Gap(20), style.Background(appPalette().panel))
		components.Text("Move to design").Style(style.FontSize(20), style.FontWeight(style.Bold))
		components.Text(what).Style(style.TextColor(appPalette().muted))
		ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
			components.Text("Design").Style(style.FontWeight(500))
			ui.Select(target, names).Key("move-target").Label("Design").Style(style.Width(style.Fill))
		})
		ui.Show(live(func() bool { return d.err != "" }), func() {
			ui.Text(live(func() string { return d.err })).Style(style.TextColor(style.Palette.Danger))
		})
		ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Justify(style.End)).Children(func() {
			components.Button("Cancel", components.ButtonSecondary).OnClick(func() { d.open = false })
			components.Button("Move", components.ButtonPrimary).Disabled(live(func() bool { return d.target == "" })).OnClick(func() {
				i := slices.Index(names, d.target)
				if i < 0 {
					return
				}
				if err := a.moveSelection(targets[i]); err != nil {
					d.err = err.Error()
					return
				}
				d.open = false
			})
		})
	})
}

// moveSelection moves the selected layers to the design at path, opening it.
// The layers are added there before they leave here, and each design keeps
// its half of the move as an undo step.
func (a *editorApp) moveSelection(path string) error {
	s := a.cv
	var boxes []ble.Rect
	for _, e := range s.SelectionNodes() {
		n := s.DocNode(e)
		if n == nil {
			continue
		}
		// Moving a component's origin would leave its instances here without it.
		reusable := false
		n.Each(func(x *ble.Node) bool {
			reusable = reusable || x.Reusable()
			return !reusable
		})
		if reusable {
			return errors.New("a component can't move to another design; move an instance of it instead")
		}
		boxes = append(boxes, s.layout().Boxes[e])
	}
	raw, _, err := s.clipboardString()
	if err != nil {
		return err
	}
	var payload clipPayload
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return fmt.Errorf("read the layers to move: %w", err)
	}
	from, to := projects.ShortPath(a.doc.Path()), projects.ShortPath(path)
	a.showDesign(path)
	target := a.openEditor(path)
	if target == nil {
		return fmt.Errorf("%s did not open", to)
	}
	if err := target.cv.receiveMoved(payload, boxes, "Move from "+from); err != nil {
		return err
	}
	var nodes []*ble.Node
	for _, e := range s.SelectionNodes() {
		if n := s.DocNode(e); n != nil {
			nodes = append(nodes, n)
		}
	}
	s.WS.Coalesce("")
	if err := s.WS.Edit("Move to "+to, func(d *ble.Document) error {
		for _, n := range nodes {
			if found := d.Find(n.ID); found != nil {
				found.Remove()
			}
		}
		return nil
	}); err != nil {
		return err
	}
	s.Sel = nil
	return nil
}

// openEditor is the editor of the project's open design at path, or nil.
func (a *editorApp) openEditor(path string) *editorApp {
	if a.space == nil {
		return nil
	}
	want := ble.CanonicalDocumentPath(path)
	for _, tab := range a.space.tabs {
		if ble.CanonicalDocumentPath(tab.doc.Path()) == want {
			return tab
		}
	}
	return nil
}

// receiveMoved adds layers moved from another design at the top level,
// keeping their arrangement, to the right of this design's artwork. boxes are
// where the layers were laid out there; a size that came from their parent's
// layout there becomes fixed.
func (s *canvas) receiveMoved(p clipPayload, boxes []ble.Rect, label string) error {
	defs, nodes, err := p.parse()
	if err != nil {
		return err
	}
	if len(nodes) != len(boxes) {
		return errors.New("the layers to move changed; try again")
	}
	x0, y0 := s.TopLevelFreeSpot()
	minX, minY := boxes[0].X, boxes[0].Y
	for _, box := range boxes {
		minX, minY = min(minX, box.X), min(minY, box.Y)
	}
	s.WS.Coalesce("")
	err = s.WS.Edit(label, func(d *ble.Document) error {
		notes, err := d.MergeClipDefs(defs, p.Vars, nodes, p.Imports, p.Themes, p.Directory)
		if err != nil {
			return err
		}
		if len(notes) > 0 {
			s.Status = strings.Join(notes, "; ")
		}
		for _, n := range slices.Concat(defs, nodes) {
			s.AdoptStoredImages(d, n)
		}
		newID := d.IDAllocator()
		for i, n := range nodes {
			box := boxes[i]
			n.ReID(newID)
			n.Set("x", x0+box.X-minX)
			n.Set("y", y0+box.Y-minY)
			if n.Value("width") == "fill_container" {
				n.Set("width", box.W)
			}
			if n.Value("height") == "fill_container" {
				n.Set("height", box.H)
			}
			d.AddChild(nil, n)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return s.SelectByID(nodeIDs(nodes))
}
