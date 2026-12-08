package editor

// library_update_view.go: update status, the update preview and the apply
// action for a project's vendored libraries, plus the dashboard badge.

import (
	"blueline/internal/ble"
	"blueline/internal/libraries"
	"blueline/internal/projects"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// libraryUpdates is the update state of a project's vendored libraries: how
// each compares with the global store, and the update being previewed.
type libraryUpdates struct {
	statuses map[string]projects.LibraryStatus // by slug
	scanned  time.Time
	plan     *projects.LibraryUpdatePlan // the open preview
	confirm  bool                        // overwrite of local changes asked for
	err      string
	message  string // outcome of the last applied update
}

func (l *projectLibraries) refreshStatus(store libraries.Store, force bool) {
	if !force && time.Since(l.updates.scanned) < libraryRescan {
		return
	}
	l.updates.scanned = time.Now()
	l.updates.statuses = map[string]projects.LibraryStatus{}
	for _, lib := range l.items {
		if status, err := projects.CheckLibrary(lib, store); err == nil {
			l.updates.statuses[lib.Slug] = status
		}
	}
}

func (l *projectLibraries) updateCount() int {
	n := 0
	for _, s := range l.updates.statuses {
		if s.UpdateAvailable {
			n++
		}
	}
	return n
}

func (l *projectLibraries) openUpdate(p projects.Project, store libraries.Store, lib projects.VendoredLibrary) {
	l.updates.err, l.updates.message, l.updates.confirm = "", "", false
	plan, err := projects.PlanLibraryUpdate(p, store, lib.Slug)
	if err != nil {
		l.updates.err = err.Error()
		return
	}
	l.updates.plan = &plan
}

func (l *projectLibraries) closeUpdate() {
	l.updates.plan, l.updates.confirm, l.updates.err = nil, false, ""
}

func (l *projectLibraries) applyUpdate(p projects.Project, store libraries.Store, overwrite bool) {
	plan := l.updates.plan
	result, err := appTools.ApplyLibraryUpdate(p, store, plan.Library.Slug, overwrite)
	var modified *projects.LocallyModifiedError
	if errors.As(err, &modified) {
		l.updates.confirm = true
		return
	}
	if err != nil {
		l.updates.err = err.Error()
		return
	}
	l.updates.message = fmt.Sprintf("Updated %s to revision %d.", plan.Library.Name, result.ToRevision)
	if len(result.Dropped) > 0 {
		l.updates.message += " Unbound: " + lossSummary(result.Dropped) + "."
	}
	l.closeUpdate()
	l.refresh(p, true)
	l.refreshStatus(store, true)
}

func lossSummary(losses []ble.BindingLoss) string {
	parts := make([]string, len(losses))
	for i, loss := range losses {
		parts[i] = fmt.Sprintf("$%s (%s)", loss.Token, loss.Reason)
	}
	return strings.Join(parts, ", ")
}

// libraryStatusBadges shows what differs between lib and its global source.
func (d *dashboard) libraryStatusBadges(lib projects.VendoredLibrary) {
	status, ok := d.projectLibs.updates.statuses[lib.Slug]
	if !ok {
		return
	}
	if status.UpdateAvailable {
		components.Badge("Update available", components.BadgeOptions{Tone: components.BadgeAccent})
	}
	if status.LocallyModified {
		components.Badge("Modified locally", components.BadgeOptions{Tone: components.BadgeWarning})
	}
	if status.SourceMissing {
		components.Badge("Source missing", components.BadgeOptions{Tone: components.BadgeDanger})
	}
}

// libraryUpdateButton opens the update preview of a library with an update.
func (d *dashboard) libraryUpdateButton(p projects.Project, lib projects.VendoredLibrary) {
	if !d.projectLibs.updates.statuses[lib.Slug].UpdateAvailable {
		return
	}
	components.Button("Update…", components.ButtonPrimary).Label("Update " + lib.Name).Tooltip("Review what changes in " + lib.Name).
		OnClick(func() { d.projectLibs.openUpdate(p, d.libs.store, lib) })
}

// libraryUpdateView is the preview of the open update: the diff, the
// instances it would break and the bindings it would drop.
func (d *dashboard) libraryUpdateView(p projects.Project, lib projects.VendoredLibrary) {
	u := &d.projectLibs.updates
	if u.plan == nil || u.plan.Library.Slug != lib.Slug {
		return
	}
	plan := u.plan
	colors := appPalette()
	ui.Column().Key("update-"+lib.Slug).Style(style.Width(style.Fill), style.Gap(10), style.Padding(12), style.Radius(8), style.Background(colors.panel), style.BorderWidth(1), style.BorderColor(colors.border)).Children(func() {
		components.Text(fmt.Sprintf("Update %s: revision %d to %d", lib.Name, plan.FromRevision, plan.ToRevision)).Style(style.FontWeight(style.Bold))
		if plan.Diff.Empty() {
			components.Text("No component or contract changes; only the library's other content differs.").Style(style.FontSize(12), style.TextColor(colors.muted))
		}
		diffLines(colors.muted, plan.Diff)
		breakingLines(plan.Breaking)
		if len(plan.BindingLosses) > 0 {
			components.Text("These bindings will be removed").Style(style.FontWeight(style.Bold), style.FontSize(12), style.TextColor(style.Palette.Warning))
			for _, loss := range plan.BindingLosses {
				components.Text(fmt.Sprintf("$%s: %s", loss.Token, loss.Reason)).Style(style.FontSize(12))
			}
		}
		if u.confirm {
			components.Text("This copy was modified in the project. Updating replaces those changes.").Style(style.FontSize(12), style.TextColor(style.Palette.Warning))
		}
		if u.err != "" {
			components.Text(u.err).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
		}
		ui.Row().Style(style.Gap(8)).Children(func() {
			label := "Apply update"
			if u.confirm {
				label = "Overwrite and update"
			}
			components.Button(label, components.ButtonPrimary).Label(label + " to " + lib.Name).OnClick(func() { d.projectLibs.applyUpdate(p, d.libs.store, u.confirm) })
			components.Button("Cancel", components.ButtonGhost).Label("Cancel update of " + lib.Name).OnClick(d.projectLibs.closeUpdate)
		})
	})
}

func diffLines(muted style.Color, diff ble.LibraryDiff) {
	section := func(title string, lines []string) {
		if len(lines) == 0 {
			return
		}
		components.Text(title).Style(style.FontWeight(style.Bold), style.FontSize(12))
		for _, line := range lines {
			components.Text(line).Style(style.FontSize(12), style.TextColor(muted))
		}
	}
	names := func(list []ble.ComponentChange) []string {
		out := make([]string, len(list))
		for i, comp := range list {
			out[i] = comp.ID
			if comp.Name != "" {
				out[i] = comp.Name + " (" + comp.ID + ")"
			}
		}
		return out
	}
	tokens := func(list []ble.ContractToken) []string {
		out := make([]string, len(list))
		for i, token := range list {
			out[i] = fmt.Sprintf("$%s (%s)", token.Name, token.Type)
		}
		return out
	}
	section("Components added", names(diff.ComponentsAdded))
	section("Components changed", names(diff.ComponentsChanged))
	section("Components removed", names(diff.ComponentsRemoved))
	section("Tokens added", tokens(diff.TokensAdded))
	section("Tokens removed", tokens(diff.TokensRemoved))
	retyped := make([]string, len(diff.TokensRetyped))
	for i, t := range diff.TokensRetyped {
		retyped[i] = fmt.Sprintf("$%s: %s to %s", t.Name, t.From, t.To)
	}
	defaults := make([]string, len(diff.TokensDefaultChanged))
	for i, t := range diff.TokensDefaultChanged {
		defaults[i] = fmt.Sprintf("$%s: %v to %v", t.Name, t.From, t.To)
	}
	section("Tokens retyped", retyped)
	section("Token defaults changed", defaults)
}

func breakingLines(breaking []projects.DesignBreakage) {
	if len(breaking) == 0 {
		return
	}
	danger := style.Palette.Danger
	components.Text("These instances will break").Style(style.FontWeight(style.Bold), style.FontSize(12), style.TextColor(danger))
	for _, design := range breaking {
		for _, use := range design.Usages {
			what := fmt.Sprintf("%s: %s uses %s, which no longer exists", design.Design, use.Instance, use.Component)
			if !use.Removed() {
				what = fmt.Sprintf("%s: %s overrides %q on %s, which no longer exists", design.Design, use.Instance, use.Path, use.Component)
			}
			components.Text(what).Style(style.FontSize(12), style.TextColor(danger))
		}
	}
}

// updateBadges counts, per project, the libraries with an update available,
// rescanned at most once per libraryRescan.
type updateBadges struct {
	counts  map[string]int
	scanned time.Time
}

func (b *updateBadges) count(all []projects.Project, store libraries.Store, ready bool) map[string]int {
	if !ready {
		return nil
	}
	if b.counts == nil || time.Since(b.scanned) >= libraryRescan {
		b.scanned = time.Now()
		b.counts = map[string]int{}
		for _, p := range all {
			if n := projects.LibrariesWithUpdates(p, store); n > 0 {
				b.counts[p.Path] = n
			}
		}
	}
	return b.counts
}

func updateCountLabel(n int) string {
	if n == 1 {
		return "1 library update"
	}
	return fmt.Sprintf("%d library updates", n)
}
