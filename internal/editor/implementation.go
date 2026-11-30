package editor

// implementation.go shows, for a project that tracks implementation, which
// screens and components have been implemented in code and whether the design
// or the code has changed since, with the actions to mark or unlink them.

import (
	"blueline/internal/ble"
	"blueline/internal/errreport"
	"blueline/internal/implementation"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
)

// implementationPoll is how often the files behind the statuses are checked
// for changes; the view redraws every frame, so hashing is left to changes.
const implementationPoll = time.Second

type fileStamp struct {
	path   string
	size   int64
	mtime  int64
	exists bool
}

// implementationState holds the statuses of the open design's links. They are
// recomputed when the design changes, after an action, and when the sidecar
// file or one of the code files changes size or time.
type implementationState struct {
	root, path string // the project and design the state is for
	design     string // the design's name in links
	doc        *ble.Document
	rev        uint64
	file       implementation.File
	checks     map[string]implementation.Check  // by node id
	details    map[string]implementation.Detail // by node id; filled in after the checks
	watched    []fileStamp
	polled     time.Time
	stale      bool // an action changed the file
	detailGen  int  // the refresh the details belong to
}

func statFile(path string) fileStamp {
	fi, err := os.Stat(path)
	if err != nil {
		return fileStamp{path: path}
	}
	return fileStamp{path, fi.Size(), fi.ModTime().UnixNano(), true}
}

// watchStamps are the files the statuses depend on besides the design: the
// project's file and the code of this design's links.
func (st *implementationState) watchStamps() []fileStamp {
	stamps := []fileStamp{statFile(implementation.Path(st.root))}
	for _, l := range st.file.ForDesign(st.design) {
		for _, c := range l.Code {
			stamps = append(stamps, statFile(filepath.Join(st.root, filepath.FromSlash(c.Path))))
		}
	}
	return stamps
}

// refresh brings the statuses up to date with the design in doc, which is
// saved at path in the project at root. It reports whether they were recomputed.
func (st *implementationState) refresh(root, path string, doc *ble.Document) bool {
	if st.root != root || st.path != path {
		// The generation never restarts, so a stale load cannot match a later one.
		*st = implementationState{root: root, path: path, stale: true, detailGen: st.detailGen}
		st.design, _ = implementation.DesignRel(root, path)
	}
	changed := st.stale || st.doc != doc || st.rev != doc.Revision()
	if !changed && time.Since(st.polled) >= implementationPoll {
		st.polled = time.Now()
		changed = !slices.Equal(st.watched, st.watchStamps())
	}
	if !changed {
		return false
	}
	st.stale, st.doc, st.rev = false, doc, doc.Revision()
	st.detailGen++
	st.file, st.checks = implementation.File{}, map[string]implementation.Check{}
	if file, err := implementation.Load(root); err == nil {
		st.file = file
	}
	if st.file.Enabled && st.design != "" {
		for _, l := range st.file.ForDesign(st.design) {
			if check, err := l.Check(root, doc); err == nil {
				st.checks[l.Node] = check
			}
		}
	}
	st.watched, st.polled = st.watchStamps(), time.Now()
	return true
}

// loadDetails works out what changed behind each stale link of the design in
// doc. It runs git, so it happens off the UI thread; the details shown stay
// until the new ones arrive, and the new ones are dropped when a later refresh
// has superseded them.
func (st *implementationState) loadDetails(win *mygo.Window, doc *ble.Document) {
	stale := map[string]implementation.Check{}
	for node, check := range st.checks {
		if check.Status == implementation.Unverified || check.Status == implementation.DesignAhead {
			stale[node] = check
		}
	}
	if len(stale) == 0 {
		st.details = nil
		return
	}
	if win == nil {
		return
	}
	root, path, gen, snapshot, links := st.root, st.path, st.detailGen, doc.Clone(), st.file.ForDesign(st.design)
	go func() {
		defer errreport.Recover()
		details := map[string]implementation.Detail{}
		for _, l := range links {
			if check, ok := stale[l.Node]; ok {
				details[l.Node] = l.Detail(root, snapshot, check)
			}
		}
		win.Update(func() {
			if st.root == root && st.path == path && st.detailGen == gen {
				st.details = details
			}
		})
	}()
}

func implementationStatusText(check implementation.Check, detail implementation.Detail) string {
	switch check.Status {
	case implementation.InSync:
		return "Implemented"
	case implementation.DesignAhead:
		text := "Design changed since it was implemented"
		if d := detail.Design; d != nil {
			text += fmt.Sprintf(": %d %s changed", d.Total, plural(d.Total, "layer", "layers"))
		}
		return text
	case implementation.Unverified:
		return "Code changed since it was last checked: " + strings.Join(implementation.CodeSummary(check, detail), ", ")
	case implementation.DesignMissing:
	}
	return "Design no longer exists"
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func (a *editorApp) implementationSection(c *ui.Context) {
	project := a.activeProject()
	if project == nil || a.doc.Path() == "" {
		return
	}
	st := &a.implementation
	if st.refresh(project.Path, a.doc.Path(), a.cv.Doc) {
		st.loadDetails(a.win, a.cv.Doc)
	}
	if !st.file.Enabled || st.design == "" {
		return
	}
	heading := func() {
		components.Text(c, "Implementation").FontSize(11).TextColor(appPalette(c).muted)
	}
	selected := a.cv.SelectionNodes()
	if len(selected) == 0 {
		heading()
		a.implementationList(c)
		return
	}
	if len(selected) > 1 {
		return
	}
	if node := a.cv.DocNode(selected[0]); node != nil {
		if _, err := implementation.Linkable(a.cv.Doc, node.ID); err == nil {
			heading()
			a.implementationNode(c, node)
		}
	}
}

func (a *editorApp) implementationList(c *ui.Context) {
	p := appPalette(c)
	links := a.implementation.file.ForDesign(a.implementation.design)
	if len(links) == 0 {
		components.Text(c, "Select a screen or component to mark it as implemented.").Wrap().FontSize(11).TextColor(p.muted)
		return
	}
	for _, l := range links {
		check := a.implementation.checks[l.Node]
		node := a.cv.Doc.FindLocal(l.Node)
		ui.Column(c.Key("implementation-" + l.Node)).FillWidth().Gap(3).Children(func() {
			if node == nil {
				components.Text(c, l.Node).SingleLine()
			} else {
				name := components.Button(c.Key("implementation-select-"+l.Node), "", components.ButtonGhost).Label("Select " + node.Label()).FillWidth().Padding(0).Height(24)
				name.Children(func() {
					ui.Row(c).FillWidth().Children(func() { components.Text(c, node.Label()).SingleLine() })
				})
				if name.Clicked() {
					a.cv.selectNode(l.Node)
				}
			}
			components.Text(c, implementationStatusText(check, a.implementation.details[l.Node])).FontSize(11).TextColor(p.muted).Wrap()
		})
	}
}

func (a *editorApp) implementationNode(c *ui.Context, node *ble.Node) {
	p := appPalette(c)
	st := &a.implementation
	link, linked := st.file.Find(st.design, node.ID)
	status := "Not implemented"
	if linked {
		status = implementationStatusText(st.checks[node.ID], st.details[node.ID])
	}
	components.Text(c, status).FontSize(11).TextColor(p.muted).Wrap()
	ui.Row(c).FillWidth().Wrap().Gap(6).Children(func() {
		mark := components.Button(c.Key("implementation-mark"), "Mark implemented", components.ButtonSecondary).Padding(0, 8).Height(24)
		if mark.Clicked() {
			a.markImplemented(node.ID, !linked)
		}
		if !linked {
			return
		}
		change := components.Button(c.Key("implementation-change"), "Change code files…", components.ButtonSecondary).Padding(0, 8).Height(24)
		if change.Clicked() {
			a.markImplemented(node.ID, true)
		}
		remove := components.Button(c.Key("implementation-remove"), "Remove link", components.ButtonSecondary).Padding(0, 8).Height(24)
		if remove.Clicked() {
			_, err := implementation.Unlink(st.root, st.design, link.Node)
			st.stale = true
			a.showError(err)
		}
	})
}

// markImplemented stamps the node with the current design and code. With
// chooseFiles the person picks the code files first; without, the link keeps its own.
func (a *editorApp) markImplemented(nodeID string, chooseFiles bool) {
	st := &a.implementation
	stamp := func(paths []string) {
		st.stale = true
		node, err := implementation.Linkable(a.cv.Doc, nodeID)
		if err == nil {
			_, err = implementation.Mark(st.root, st.design, node, paths)
		}
		a.showError(err)
	}
	if !chooseFiles {
		stamp(nil)
		return
	}
	if a.win == nil {
		return
	}
	win, root := a.win, st.root
	go func() {
		defer errreport.Recover()
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: "Choose the code files", DefaultPath: root, Multiple: true})
		win.Update(func() {
			switch {
			case errors.Is(err, mygo.ErrCanceled), err == nil && len(paths) == 0:
			case err != nil:
				a.showError(err)
			default:
				stamp(paths)
			}
		})
	}()
}
