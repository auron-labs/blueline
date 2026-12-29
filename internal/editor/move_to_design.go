package editor

// move_to_design.go moves the selected layers into another design of the
// project. They carry the components, tokens and imports they use, as a
// copy and paste between the designs would, and arrive at the top level of
// the other design, clear of its artwork.

import (
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"blueline/internal/projects"
	"errors"
	"fmt"
	"slices"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// moveDialog asks which design the selection moves to.
type moveDialog struct {
	open   bool
	target string // name of the chosen design
	// targets are the designs that can take the selection, found on opening.
	targets []string
	err     string
}

// moveTargets are the project's other designs the selection can move to.
func (a *editorApp) moveTargets() []string {
	if a.doc == nil || a.space == nil {
		return nil
	}
	here := docpath.Canonical(a.doc.Path())
	var paths []string
	for _, design := range a.nav.designs {
		if design.Err == nil && docpath.Canonical(design.Path) != here {
			paths = append(paths, design.Path)
		}
	}
	return paths
}

func (a *editorApp) openMoveDialog() {
	a.moveTo = moveDialog{open: true}
	payload, err := a.cv.clipboardPayload()
	if err != nil {
		a.moveTo.err = err.Error()
		return
	}
	for _, path := range a.moveTargets() {
		if err := ble.CheckImportsInto(path, payload.Imports); err != nil {
			a.moveTo.err = err.Error()
			continue
		}
		a.moveTo.targets = append(a.moveTo.targets, path)
	}
	if len(a.moveTo.targets) > 0 {
		// Only say why a design is missing when none is left to choose.
		a.moveTo.target, a.moveTo.err = projects.ShortPath(a.moveTo.targets[0]), ""
	}
}

func (a *editorApp) moveDialogView() {
	d := &a.moveTo
	open := bound(func() bool { return d.open }, func(v bool) { d.open = v })
	components.Dialog(open, components.DialogOptions{Label: "Move to design"}, func(panel ui.Element) {
		observeModal(panel)
		targets := d.targets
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
		panel.Style(style.Width(420), style.Padding(28), style.Gap(20), style.Background(palette.panel))
		components.Text("Move to design").Style(style.FontSize(20), style.FontWeight(style.Bold))
		components.Text(what).Style(style.TextColor(palette.muted))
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
	// The layers move as they are designed, not as a preview lays them out.
	restore := s.SetAsidePreviews()
	defer restore()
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
		boxes = append(boxes, s.layout().Boxes.At(e))
	}
	payload, err := s.clipboardPayload()
	if err != nil {
		return err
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
	nodes := s.SelectedDocNodes()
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
	return a.space.openEditor(path)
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
	all, _ := ble.UnionAll(boxes...)
	s.WS.Coalesce("")
	err = s.WS.Edit(label, func(d *ble.Document) error {
		if err := s.adopt(d, p, defs, nodes); err != nil {
			return err
		}
		newID := d.IDAllocator()
		for i, n := range nodes {
			box := boxes[i]
			screen := ble.ReIDScreen(n, newID, p.Screens[n.ID])
			n.Set("x", x0+box.X-all.X)
			n.Set("y", y0+box.Y-all.Y)
			if n.Value("width") == "fill_container" {
				n.Set("width", box.W)
			}
			if n.Value("height") == "fill_container" {
				n.Set("height", box.H)
			}
			d.AddChild(nil, n)
			if screen != nil && n.Type == "frame" {
				d.SetResponsive(n.ID, screen)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return s.SelectByID(nodeIDs(nodes))
}
