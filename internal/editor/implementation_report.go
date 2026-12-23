package editor

// implementation_report.go is the Implementation tab: the whole project's
// links that are not in sync and its screens and components with no link.

import (
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"blueline/internal/implementation"
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/framework/logging"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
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
	failure string // why they could not all be read, as last logged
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
	// What was read before a failure still says whether the files changed; the
	// report itself says what is unreadable.
	file, stamps, err := implementation.ReportSources(root)
	failure := ""
	if err != nil {
		failure = err.Error()
	}
	if failure != "" && failure != st.failure {
		logging.ReportUnexpected(context.Background(), slog.Default(), "implementationReport.poll", "editor", fmt.Errorf("implementation files of %s: %w", root, err))
	}
	st.failure = failure
	st.enabled, st.files = file.Enabled, fmt.Sprint(stamps)
	return st.enabled
}

func (a *editorApp) implementationTracked() bool {
	project := a.activeProject()
	return project != nil && a.implementationReport.poll(project.Path)
}

// openDesigns are the documents of the project's open designs. Snapshots are
// taken on the UI thread because the report reads them from another.
func (a *editorApp) openDesigns() (snapshots map[string]*ble.Document, revisions string) {
	apps := []*editorApp{a}
	if a.space != nil {
		apps = a.space.editors
	}
	snapshots = map[string]*ble.Document{}
	var b strings.Builder
	for _, app := range apps {
		if app.cv == nil {
			continue
		}
		path := docpath.Canonical(app.doc.Path())
		fmt.Fprintf(&b, "%s:%d;", path, app.cv.Doc.Revision())
		snapshots[path] = app.cv.Doc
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
			if doc, ok := open[docpath.Canonical(implementation.DesignPath(root, design))]; ok {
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
		update(win, func() { apply(report, err) })
	}()
}

func (a *editorApp) implementationPanel() {
	rebuilt(func() {
		p := appPalette()
		a.refreshImplementationReport()
		st := &a.implementationReport
		switch {
		case st.err != nil:
			components.Text("The implementation status could not be read: " + st.err.Error()).Style(s.TextColor(p.danger))
			return
		case !st.loaded:
			components.Text("Checking the project…").Style(s.TextColor(p.muted))
			return
		}
		t := st.report.Totals
		attention := t.NotInSync() + t.Unlinked + t.Undesigned
		if attention == 0 {
			components.Text(fmt.Sprintf("Everything is implemented. %d in sync.", t.InSync)).Style(s.TextColor(p.muted))
			return
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			components.Text(fmt.Sprintf("%d need attention · %d in sync", attention, t.InSync)).Style(s.FontSize(12), s.TextColor(p.muted), s.Grow(1))
			components.Button("Reconcile…", components.ButtonSecondary).Key("implementation-reconcile").Disabled(live(func() bool { return a.panel().running })).OnClick(func() {
				a.reconcile()
			})
		})
		for _, d := range st.report.Designs {
			a.implementationDesign(d)
		}
		if len(st.report.Undesigned) > 0 {
			a.implementationUndesigned(st.report.Undesigned)
		}
	})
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

func (a *editorApp) implementationUndesigned(files []string) {
	p := appPalette()
	ui.Column().Key("implementation-undesigned").Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		ui.Row().Style(s.Width(s.Fill)).Children(func() {
			components.Text("No design").Style(s.FontSize(12), s.TextColor(p.tertiary), s.SingleLine(true))
			ui.Spacer()
			components.Text(strconv.Itoa(len(files))).Style(s.FontSize(12), s.TextColor(p.tertiary))
		})
		shown := files
		if hidden := len(files) - maxUndesignedRows; hidden > 0 && !a.implementationReport.undesignedExpanded {
			shown = files[:maxUndesignedRows]
		}
		for _, file := range shown {
			a.implementationUntracked("code/"+file, lucide.FileCode, file, "No design", nil, func(root string) error {
				return implementation.SetCodeIgnored(root, file, true)
			})
		}
		if hidden := len(files) - len(shown); hidden > 0 {
			components.Button(fmt.Sprintf("Show %d more", hidden), components.ButtonGhost).Key("implementation-show-more").OnClick(func() {
				a.implementationReport.undesignedExpanded = true
			})
		}
	})
}

func (a *editorApp) implementationDesign(d implementation.DesignReport) {
	p := appPalette()
	stale := d.StaleCount()
	if stale+len(d.Unlinked) == 0 {
		return
	}
	name := docpath.Title(d.Design)
	ui.Column().Key("implementation-design-"+d.FilePath).Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		ui.Row().Style(s.Width(s.Fill)).Children(func() {
			components.Text(name).Style(s.FontSize(12), s.TextColor(p.tertiary), s.SingleLine(true))
			ui.Spacer()
			components.Text(strconv.Itoa(stale+len(d.Unlinked))).Style(s.FontSize(12), s.TextColor(p.tertiary))
		})
		if d.Error != "" {
			components.Text("This design could not be read: "+d.Error).Style(s.FontSize(11), s.TextColor(p.danger))
		}
		for _, l := range d.Links {
			if l.Status != implementation.InSync {
				a.implementationLinkRow(d, l)
			}
		}
		for _, n := range d.Unlinked {
			a.implementationUntracked(d.FilePath+"/"+n.ID, lucide.CircleDashed, n.Name, "Not implemented", func() { a.selectDesignLayer(d.FilePath, n.ID) }, func(root string) error {
				return implementation.SetNodeIgnored(root, d.Design, n.ID, true)
			})
		}
		if synced := len(d.Links) - stale; synced > 0 {
			components.Text(fmt.Sprintf("%d in sync", synced)).Style(s.FontSize(12), s.TextColor(p.tertiary))
		}
	})
}

func (a *editorApp) implementationLinkRow(d implementation.DesignReport, l implementation.LinkReport) {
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
	ui.Column().Key("implementation-link-" + d.FilePath + "/" + l.Node).Style(s.Width(s.Fill)).Children(func() {
		a.implementationRow(d.FilePath+"/"+l.Node, lucide.CircleAlert, title, detail, func() { a.selectDesignLayer(d.FilePath, l.Node) })
		// A tokens link's changes are tokens, which are not layers to select.
		if l.Status == implementation.DesignAhead && l.Node != implementation.TokensNode && l.Detail != nil && l.Detail.Design != nil {
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(4), s.Padding(0, 0, 0, 30)).Children(func() {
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
					b := components.Button(label, components.ButtonGhost).Key("implementation-layer-"+d.FilePath+"/"+ch.Layer).Label("Select "+label).Style(s.Padding(0, 4), s.Height(20))
					b.OnClick(func() {
						a.selectDesignLayer(d.FilePath, ch.Layer)
					})
				}
			})
		}
	})
}

// implementationUntracked is a row for a screen or code with no link, with
// Don't track below it. selectIt is nil for code, which has no layer to select.
func (a *editorApp) implementationUntracked(key string, icon func() *ui.SVG, title, detail string, selectIt func(), ignore func(root string) error) {
	ui.Column().Key("implementation-untracked-" + key).Style(s.Width(s.Fill)).Children(func() {
		a.implementationRow(key, icon, title, detail, selectIt)
		ui.Row().Style(s.Width(s.Fill), s.Padding(0, 0, 0, 30)).Children(func() {
			b := components.Button("Don't track", components.ButtonGhost).Key("implementation-ignore-"+key).Label("Don't track "+title).Style(s.Padding(0, 4), s.Height(20))
			b.OnClick(func() {
				a.ignoreImplementation(ignore)
			})
		})
	})
}

func (a *editorApp) implementationRow(key string, icon func() *ui.SVG, title, detail string, selectIt func()) {
	p := appPalette()
	content := func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			components.Icon(icon()).Style(s.Width(14), s.Height(14), s.TextColor(p.tertiary))
			ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
				components.Text(title)
				components.Text(detail).Style(s.FontSize(11), s.TextColor(p.muted))
			})
		})
	}
	if selectIt == nil {
		ui.Column().Key("implementation-row-"+key).Style(s.Width(s.Fill), s.Padding(6, 8)).Children(content)
		return
	}
	row := components.Button("", components.ButtonGhost).Key("implementation-row-"+key).Label("Select "+title).Style(s.Width(s.Fill), s.Padding(6, 8))
	row.Children(content)
	row.OnClick(func() {
		selectIt()
	})
}

// selectDesignLayer opens the design at path, when it is not the shown one,
// and selects the layer. The tokens of a design system have no layer.
func (a *editorApp) selectDesignLayer(path, nodeID string) {
	target := a
	if docpath.Canonical(path) != docpath.Canonical(a.doc.Path()) {
		a.showDesign(path)
		if target = a.openEditor(path); target == nil {
			return
		}
	}
	if nodeID != implementation.TokensNode {
		target.showError(target.cv.SelectByID([]string{nodeID}))
	}
}
