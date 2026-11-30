package editor

// implementation_report.go is the Implementation tab: the whole project's
// links that are not in sync and its screens and components with no link.

import (
	"blueline/internal/ble"
	"blueline/internal/implementation"
	"blueline/internal/projects"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/auron-labs/mygo-framework/v2/errorreport"

	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo/ui"
)

// maxLayerButtons caps the changed layers a design-ahead row offers to select.
const maxLayerButtons = 5

// maxUndesignedRows caps the code files listed before Show more.
const maxUndesignedRows = 20

// implementationReport holds the project's report. The files it depends on are
// polled; the open designs are compared by revision, so the report follows
// edits that are not saved yet. It is computed off the UI thread, since it runs git.
type implementationReport struct {
	root    string
	enabled bool
	polled  time.Time
	files   string // what the files the report depends on looked like at the last poll
	shown   string // what the shown report was computed from
	running bool
	report  implementation.ProjectReport
	loaded  bool
	err     error

	undesignedExpanded bool // Show more was chosen
}

// poll reports whether the project at root tracks implementation, checking its
// file at most once a second.
func (st *implementationReport) poll(root string) bool {
	if st.root != root {
		*st = implementationReport{root: root}
	}
	if time.Since(st.polled) < implementationPoll {
		return st.enabled
	}
	st.polled = time.Now()
	file, err := implementation.Load(root)
	st.enabled = err == nil && file.Enabled
	var b strings.Builder
	paths := []string{implementation.Path(root)}
	if entries, err := os.ReadDir(projects.DesignDir(root)); err == nil {
		for _, e := range entries {
			paths = append(paths, filepath.Join(projects.DesignDir(root), e.Name()))
		}
	}
	for _, l := range file.Links {
		for _, c := range l.Code {
			paths = append(paths, filepath.Join(root, filepath.FromSlash(c.Path)))
		}
	}
	for _, p := range paths {
		fmt.Fprintf(&b, "%v;", statFile(p))
	}
	st.files = b.String()
	return st.enabled
}

func (a *editorApp) implementationTracked() bool {
	project := a.activeProject()
	return project != nil && a.implementationReport.poll(project.Path)
}

// openDesigns are the documents of the project's open tabs. Snapshots are
// taken on the UI thread because the report reads them from another.
func (a *editorApp) openDesigns() (snapshots map[string]*ble.Document, revisions string) {
	tabs := []*editorApp{a}
	if a.space != nil {
		tabs = a.space.tabs
	}
	snapshots = map[string]*ble.Document{}
	var b strings.Builder
	for _, tab := range tabs {
		if tab.cv == nil {
			continue
		}
		path := ble.CanonicalDocumentPath(tab.doc.Path())
		fmt.Fprintf(&b, "%s:%d;", path, tab.cv.Doc.Revision())
		snapshots[path] = tab.cv.Doc
	}
	return snapshots, b.String()
}

// refreshImplementationReport starts a new report when the files or an open design changed since
// the one shown, unless one is already running.
func (a *editorApp) refreshImplementationReport() {
	st := &a.implementationReport
	open, revisions := a.openDesigns()
	signature := st.files + revisions
	if st.running || (st.loaded && st.shown == signature) {
		return
	}
	root := st.root
	for path, doc := range open {
		open[path] = doc.Clone()
	}
	compute := func() (implementation.ProjectReport, error) {
		return implementation.Report(root, "", func(design string) (*ble.Document, error) {
			if doc, ok := open[ble.CanonicalDocumentPath(implementation.DesignPath(root, design))]; ok {
				return doc, nil
			}
			return implementation.LoadDesign(root, design)
		})
	}
	apply := func(report implementation.ProjectReport, err error) {
		st.running = false
		if st.root != root {
			return
		}
		st.report, st.err, st.loaded, st.shown = report, err, true, signature
	}
	st.running = true
	if a.win == nil {
		apply(compute())
		return
	}
	win := a.win
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("editorApp.refreshImplementationReport", "editor")
		report, err := compute()
		win.Update(func() { apply(report, err) })
	}()
}

func (a *editorApp) implementationPanel(c *ui.Context) {
	p := appPalette(c)
	a.refreshImplementationReport()
	st := &a.implementationReport
	switch {
	case st.err != nil:
		components.Text(c, "The implementation status could not be read: "+st.err.Error()).Wrap().TextColor(p.danger)
		return
	case !st.loaded:
		components.Text(c, "Checking the project…").TextColor(p.muted)
		return
	}
	t := st.report.Totals
	attention := t.NotInSync() + t.Unlinked + t.Undesigned
	if attention == 0 {
		components.Text(c, fmt.Sprintf("Everything is implemented. %d in sync.", t.InSync)).Wrap().TextColor(p.muted)
		return
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
		components.Text(c, fmt.Sprintf("%d need attention · %d in sync", attention, t.InSync)).FontSize(12).TextColor(p.muted).Grow(1)
		if components.Button(c.Key("implementation-reconcile"), "Reconcile…", components.ButtonSecondary).Disabled(a.panel().running).Clicked() {
			a.reconcile()
		}
	})
	for _, d := range st.report.Designs {
		a.implementationDesign(c, d)
	}
	if len(st.report.Undesigned) > 0 {
		a.implementationUndesigned(c, st.report.Undesigned)
	}
}

// reconcileRequest is what Reconcile puts in the composer. It is not sent, so
// the person can narrow it first.
const reconcileRequest = "Reconcile the implementation status: bring the links that are out of sync back in line, and deal with the screens, components and code that have no link."

// reconcile fills the Agent panel's message with the reconcile request and
// chooses the implement skill for it.
func (a *editorApp) reconcile() {
	p := a.panel()
	skill := implementSkill
	p.prompt, p.skill, p.skillMenu = reconcileRequest, &skill, false
}

// ignoreImplementation sets code or a screen aside, then recomputes the report.
func (a *editorApp) ignoreImplementation(set func(root string) error) {
	st := &a.implementationReport
	if err := set(st.root); err != nil {
		reportError(err)
		return
	}
	st.shown = ""
}

func (a *editorApp) implementationUndesigned(c *ui.Context, files []string) {
	p := appPalette(c)
	ui.Column(c.Key("implementation-undesigned")).FillWidth().Gap(4).Children(func() {
		ui.Row(c).FillWidth().Children(func() {
			components.Text(c, "No design").FontSize(12).TextColor(p.tertiary).SingleLine()
			ui.Spacer(c)
			components.Text(c, strconv.Itoa(len(files))).FontSize(12).TextColor(p.tertiary)
		})
		shown := files
		if hidden := len(files) - maxUndesignedRows; hidden > 0 && !a.implementationReport.undesignedExpanded {
			shown = files[:maxUndesignedRows]
		}
		for _, file := range shown {
			a.implementationUntracked(c, "code/"+file, lucide.FileCode, file, "No design", nil, func(root string) error {
				return implementation.SetCodeIgnored(root, file, true)
			})
		}
		if hidden := len(files) - len(shown); hidden > 0 {
			if components.Button(c.Key("implementation-show-more"), fmt.Sprintf("Show %d more", hidden), components.ButtonGhost).Clicked() {
				a.implementationReport.undesignedExpanded = true
			}
		}
	})
}

func (a *editorApp) implementationDesign(c *ui.Context, d implementation.DesignReport) {
	p := appPalette(c)
	stale := d.StaleCount()
	if stale+len(d.Unlinked) == 0 {
		return
	}
	name := strings.TrimSuffix(filepath.Base(d.FilePath), ".ble")
	ui.Column(c.Key("implementation-design-" + d.FilePath)).FillWidth().Gap(4).Children(func() {
		ui.Row(c).FillWidth().Children(func() {
			components.Text(c, name).FontSize(12).TextColor(p.tertiary).SingleLine()
			ui.Spacer(c)
			components.Text(c, strconv.Itoa(stale+len(d.Unlinked))).FontSize(12).TextColor(p.tertiary)
		})
		if d.Error != "" {
			components.Text(c, "This design could not be read: "+d.Error).FontSize(11).TextColor(p.danger).Wrap()
		}
		for _, l := range d.Links {
			if l.Status != implementation.InSync {
				a.implementationLinkRow(c, d, l)
			}
		}
		for _, n := range d.Unlinked {
			a.implementationUntracked(c, d.FilePath+"/"+n.ID, lucide.CircleDashed, n.Name, "Not implemented", func() { a.selectDesignLayer(d.FilePath, n.ID) }, func(root string) error {
				return implementation.SetNodeIgnored(root, d.Design, n.ID, true)
			})
		}
		if synced := len(d.Links) - stale; synced > 0 {
			components.Text(c, fmt.Sprintf("%d in sync", synced)).FontSize(12).TextColor(p.tertiary)
		}
	})
}

func (a *editorApp) implementationLinkRow(c *ui.Context, d implementation.DesignReport, l implementation.LinkReport) {
	title := l.Name
	if title == "" {
		title = l.Node
	}
	detail := l.Summary()
	switch {
	case l.Error != "":
		detail = l.Error
	case l.Status == implementation.DesignMissing:
		detail = "The design no longer has this layer"
	case detail == "" && l.Status == implementation.DesignAhead:
		detail = "Design changed"
	case detail == "":
		detail = "Code changed"
	}
	ui.Column(c.Key("implementation-link-" + d.FilePath + "/" + l.Node)).FillWidth().Children(func() {
		a.implementationRow(c, d.FilePath+"/"+l.Node, lucide.CircleAlert, title, detail, func() { a.selectDesignLayer(d.FilePath, l.Node) })
		// A tokens link's changes are tokens, which are not layers to select.
		if l.Status == implementation.DesignAhead && l.Node != implementation.TokensNode && l.Detail != nil && l.Detail.Design != nil {
			ui.Row(c).FillWidth().Wrap().Gap(4).Padding(0, 0, 0, 30).Children(func() {
				seen := map[string]bool{}
				for _, ch := range l.Detail.Design.Changes {
					if ch.Change == "removed" || seen[ch.Layer] || len(seen) == maxLayerButtons {
						continue
					}
					seen[ch.Layer] = true
					label := ch.Name
					if label == "" {
						label = ch.Layer
					}
					b := components.Button(c.Key("implementation-layer-"+d.FilePath+"/"+ch.Layer), label, components.ButtonGhost).Label("Select "+label).Padding(0, 4).Height(20)
					if b.Clicked() {
						a.selectDesignLayer(d.FilePath, ch.Layer)
					}
				}
			})
		}
	})
}

// implementationUntracked is a row for a screen or code with no link, with
// Don't track below it. selectIt is nil for code, which has no layer to select.
func (a *editorApp) implementationUntracked(c *ui.Context, key string, icon func() *ui.SVG, title, detail string, selectIt func(), ignore func(root string) error) {
	ui.Column(c.Key("implementation-untracked-" + key)).FillWidth().Children(func() {
		a.implementationRow(c, key, icon, title, detail, selectIt)
		ui.Row(c).FillWidth().Padding(0, 0, 0, 30).Children(func() {
			b := components.Button(c.Key("implementation-ignore-"+key), "Don’t track", components.ButtonGhost).Label("Don’t track "+title).Padding(0, 4).Height(20)
			if b.Clicked() {
				a.ignoreImplementation(ignore)
			}
		})
	})
}

func (a *editorApp) implementationRow(c *ui.Context, key string, icon func() *ui.SVG, title, detail string, selectIt func()) {
	p := appPalette(c)
	content := func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			components.Icon(c, icon()).Size(14, 14).TextColor(p.tertiary)
			ui.Column(c).Grow(1).Gap(2).Children(func() {
				components.Text(c, title).Wrap()
				components.Text(c, detail).FontSize(11).TextColor(p.muted).Wrap()
			})
		})
	}
	if selectIt == nil {
		ui.Column(c.Key("implementation-row-"+key)).FillWidth().Padding(6, 8).Children(content)
		return
	}
	row := components.Button(c.Key("implementation-row-"+key), "", components.ButtonGhost).Label("Select "+title).FillWidth().Padding(6, 8)
	row.Children(content)
	if row.Clicked() {
		selectIt()
	}
}

// selectDesignLayer opens the design at path, when it is not the shown one,
// and selects the layer. The tokens of a design system have no layer.
func (a *editorApp) selectDesignLayer(path, nodeID string) {
	target := a
	if ble.CanonicalDocumentPath(path) != ble.CanonicalDocumentPath(a.doc.Path()) {
		a.showDesign(path)
		if target = a.openEditor(path); target == nil {
			return
		}
	}
	if nodeID != implementation.TokensNode {
		target.cv.selectNode(nodeID)
	}
}
