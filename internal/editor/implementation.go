package editor

// implementation.go shows, for a project that tracks implementation, whether
// the selected screen or component has been implemented in code and whether
// the design or the code has changed since, with the actions to mark or unlink
// it. The whole project's status is the Implementation tab.

import (
	"blueline/internal/ble"
	"blueline/internal/implementation"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/onevra/components"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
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
		defer errorreport.RecoverAndRepanicWithTags("implementationState.loadDetails", "editor")
		details := map[string]implementation.Detail{}
		for _, l := range links {
			if check, ok := stale[l.Node]; ok {
				details[l.Node] = l.Detail(root, snapshot, check)
			}
		}
		update(win, func() {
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

// refreshImplementation brings the statuses of the open design up to date and
// reports whether they changed.
func (a *editorApp) refreshImplementation() bool {
	project := a.activeProject()
	if project == nil || a.doc.Path() == "" {
		return false
	}
	st := &a.implementation
	if !st.refresh(project.Path, a.doc.Path(), a.cv.Doc) {
		return false
	}
	st.loadDetails(a.win, a.cv.Doc)
	return true
}

// pollImplementation has the editor look at the files behind the statuses of
// the implementation views every implementationPoll while the view being made
// lasts, and tell the views when they changed.
func (a *editorApp) pollImplementation() {
	c := ui.Current()
	var cancel func()
	var tick func()
	tick = func() {
		tracked := a.implementationReport.enabled
		if a.implementationTracked() != tracked {
			changed()
		}
		if a.rightTab() == "Implementation" {
			shown := a.implementationReport.shown
			a.refreshImplementationReport()
			if a.implementationReport.shown != shown {
				changed()
			}
		}
		if a.refreshImplementation() {
			changed()
		}
		cancel = c.After(implementationPoll, tick)
	}
	cancel = c.After(implementationPoll, tick)
	ui.OnCleanup(func() { cancel() })
}

func (a *editorApp) implementationSection() {
	rebuilt(func() {
		a.refreshImplementation()
		project := a.activeProject()
		if project == nil || a.doc.Path() == "" {
			return
		}
		st := &a.implementation
		if !st.file.Enabled || st.design == "" {
			return
		}
		selected := a.cv.SelectionNodes()
		if len(selected) != 1 {
			return
		}
		if node := a.cv.DocNode(selected[0]); node != nil {
			if _, err := implementation.Linkable(a.cv.Doc, node.ID); err == nil {
				components.Text("Implementation").Style(s.FontSize(11), s.TextColor(appPalette().muted))
				a.implementationNode(node)
			}
		}
	})
}

func (a *editorApp) implementationNode(node *ble.Node) {
	p := appPalette()
	st := &a.implementation
	link, linked := st.file.Find(st.design, node.ID)
	status := "Not implemented"
	if linked {
		status = implementationStatusText(st.checks[node.ID], st.details[node.ID])
	}
	components.Text(status).Style(s.FontSize(11), s.TextColor(p.muted))
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
		mark := components.Button("Mark implemented", components.ButtonSecondary).Key("implementation-mark").Style(s.Padding(0, 8), s.Height(24))
		mark.OnClick(func() {
			a.markImplemented(node.ID, !linked)
		})
		if !linked {
			return
		}
		change := components.Button("Change code files…", components.ButtonSecondary).Key("implementation-change").Style(s.Padding(0, 8), s.Height(24))
		change.OnClick(func() {
			a.markImplemented(node.ID, true)
		})
		remove := components.Button("Remove link", components.ButtonSecondary).Key("implementation-remove").Style(s.Padding(0, 8), s.Height(24))
		remove.OnClick(func() {
			_, err := implementation.Unlink(st.root, st.design, link.Node)
			st.stale = true
			a.showError(err)
		})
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
		defer errorreport.RecoverAndRepanicWithTags("editorApp.markImplemented", "editor")
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: "Choose the code files", DefaultPath: root, Multiple: true})
		update(win, func() {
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
