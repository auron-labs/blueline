package editor

import (
	"blueline/internal/atomicfile"
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"blueline/internal/projects"
	"blueline/internal/session"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

type tokenExchangeState struct {
	open, exporting, busy bool
	sourcePath, err       string
	source                *ble.TokenImport
	target                *session.Session
	targetPath            string
	destination, title    string
	axis, mode            string
	theme                 ble.Theme
	plan                  *ble.TokenImport
	data                  []byte
}

func (a *editorApp) tokenSystemDestination() (*session.Session, string, *ble.Document) {
	if a.cv.Doc.DesignSystem() != nil {
		return a.cv.Session, "", a.cv.Doc
	}
	if p := a.cv.Doc.Blueline; p != nil && p.DesignSystemAlias != "" {
		path := docpath.Canonical(a.cv.Doc.ImportPath(p.DesignSystemAlias))
		if s := appTools.Session(path); s != nil && s.Doc.DesignSystem() != nil {
			return s, path, s.Doc
		}
		if library := a.cv.Doc.Library(p.DesignSystemAlias); library != nil && library.DesignSystem() != nil {
			return nil, path, library
		}
	}
	return nil, "", nil
}

func (a *editorApp) showTokenImport(path string, source *ble.TokenImport, err error) {
	target, targetPath, d := a.tokenSystemDestination()
	state := tokenExchangeState{open: true, sourcePath: path, source: source, target: target, targetPath: targetPath, destination: "Current system", title: strings.TrimSuffix(strings.TrimSuffix(filepath.Base(path), ".json"), ".tokens"), axis: "mode", mode: "Default", theme: ble.Theme{}}
	if err != nil {
		state.err = err.Error()
	}
	if d == nil {
		state.destination = "New system"
	} else {
		state.theme = d.DefaultTheme()
		if target == a.cv.Session && a.catalogue.view == 0 {
			state.theme = a.catalogueTheme()
		}
		axes := slices.Sorted(maps.Keys(d.Themes))
		if !slices.Contains(axes, "mode") && len(axes) > 0 {
			state.axis = axes[0]
		}
		if state.theme[state.axis] != "" {
			state.mode = state.theme[state.axis]
		}
	}
	a.tokenExchange = state
}

func (a *editorApp) readTokenImport(path string) {
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("editorApp.readTokenImport", "editor")
		data, err := os.ReadFile(path) //nolint:gosec // G304: reads the token file the user picked
		var source *ble.TokenImport
		if err == nil {
			source, err = ble.ParseDesignTokens(data)
		}
		update(a.win, func() {
			if a.nav.closed {
				return
			}
			a.showTokenImport(path, source, err)
		})
	}()
}

func (a *editorApp) chooseTokenImport() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: "Import token JSON", Filters: []mygo.FileFilter{{Name: "Token JSON", Extensions: []string{"json", "tokens"}}}})
	if err != nil && !errors.Is(err, mygo.ErrCanceled) {
		a.tokenExchange = tokenExchangeState{open: true, err: err.Error()}
		return
	}
	if len(paths) > 0 {
		a.readTokenImport(paths[0])
	}
}

func (a *editorApp) beginTokenExport() {
	target, path, d := a.tokenSystemDestination()
	state := tokenExchangeState{open: true, exporting: true, target: target, targetPath: path, destination: "Current system", theme: ble.Theme{}}
	if d == nil {
		state.err = "Open or attach a design system before exporting tokens."
	} else {
		state.theme = d.DefaultTheme()
		if target == a.cv.Session && d.DesignSystem() != nil && a.catalogue.view == 0 {
			state.theme = a.catalogueTheme()
		}
	}
	a.tokenExchange = state
}

func (a *editorApp) tokenPreviewDocument() *ble.Document {
	x := &a.tokenExchange
	if x.destination == "New system" {
		return ble.NewDesignSystem(x.title)
	}
	if x.targetPath != "" {
		if target := appTools.Session(x.targetPath); target != nil {
			return target.Doc
		}
		_, _, d := a.tokenSystemDestination()
		return d
	}
	if x.target != nil {
		return x.target.Doc
	}
	return nil
}

func (a *editorApp) tokenExchangeView() {
	x := &a.tokenExchange
	size := ui.Current().Size()
	open := bound(func() bool { return x.open }, func(v bool) { x.open = v })
	components.Dialog(open, components.DialogOptions{Label: "Import token JSON"}, func(panel ui.Element) {
		observeChanges(panel).Label(live(func() string {
			if x.exporting {
				return "Export token JSON"
			}
			return "Import token JSON"
		})).Style(style.Width(720), style.MaxHeight(func() float32 { return size.Get().Height - 32 }), style.Padding(24), style.Gap(16), style.Background(appPalette().panel), style.Radius(12))
		ui.DynamicOn(live(a.tokenExchangeLayout), func(string) { a.tokenExchangeBody() })
	})
}

// refreshTokenPlan chooses a mode for each axis of the destination and plans
// the import, or the export, that the dialog previews.
func (a *editorApp) refreshTokenPlan() {
	x := &a.tokenExchange
	d := a.tokenPreviewDocument()
	if d == nil || x.source == nil && !x.exporting {
		return
	}
	if x.theme == nil {
		x.theme = ble.Theme{}
	}
	for axis, modes := range d.Themes {
		if len(modes) > 0 && !slices.Contains(modes, x.theme[axis]) {
			x.theme[axis] = modes[0]
		}
	}
	if !x.exporting {
		x.plan = ble.PlanTokenImport(d, x.source)
		return
	}
	var err error
	x.data, x.plan, err = ble.ExportDesignTokens(d, x.theme)
	if err != nil {
		x.err = err.Error()
	}
}

// tokenExchangeLayout identifies what the dialog shows apart from the text in
// its fields, which the dialog keeps while they are edited.
func (a *editorApp) tokenExchangeLayout() string {
	x := &a.tokenExchange
	a.refreshTokenPlan()
	var b strings.Builder
	fmt.Fprintf(&b, "%t|%t|%s|%s|%t|%t|%v|%s\n", x.exporting, x.source != nil, x.sourcePath, x.destination, x.target != nil, x.targetPath != "", x.theme, x.err)
	if d := a.tokenPreviewDocument(); d != nil {
		fmt.Fprintf(&b, "%v\n", d.Themes)
	}
	if x.plan != nil {
		fmt.Fprintf(&b, "%d|%d|%v|%v\n", len(x.plan.Tokens), x.plan.Skipped, x.plan.Diagnostics, slices.Sorted(maps.Keys(x.plan.Tokens)))
	}
	return b.String()
}

func (a *editorApp) tokenExchangeBody() {
	x := &a.tokenExchange
	label := "Import token JSON"
	if x.exporting {
		label = "Export token JSON"
	}
	components.Text(label).Style(style.FontSize(22), style.FontWeight(style.Bold))
	components.Text("DTCG 2025.10 subset · colors, px dimensions, numbers and scalar font tokens. Native libraries retain all modes, components and notes.").Style(style.FontSize(12), style.TextColor(appPalette().muted))
	if x.sourcePath != "" {
		components.Text(filepath.Base(x.sourcePath)).Style(style.FontWeight(style.Bold))
	}
	if !x.exporting && x.source != nil {
		ui.Row().Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
			components.Text("Destination")
			options := []string{"New system"}
			if x.target != nil || x.targetPath != "" {
				options = append([]string{"Current system"}, options...)
			}
			a.catalogueSelect("Import destination", func() string { return x.destination }, options, func(value string) { x.destination = value })
		})
		if x.destination == "New system" {
			components.TextBox(bound(func() string { return x.title }, func(v string) { x.title = v }), components.TextBoxOptions{}).Label("Imported system name").Placeholder("System name").Style(style.Width(style.Fill))
		}
	}
	if d := a.tokenPreviewDocument(); d != nil && (x.source != nil || x.exporting) {
		ui.Row().Style(style.Width(style.Fill), style.Gap(12), style.Wrap(true)).Children(func() {
			for _, axis := range slices.Sorted(maps.Keys(d.Themes)) {
				if len(d.Themes[axis]) == 0 {
					continue
				}
				ui.Column().Key("exchange-axis-" + axis).Style(style.Gap(4)).Children(func() {
					components.Text(axis).Style(style.FontSize(12))
					a.catalogueSelect("Token mode "+axis, func() string { return x.theme[axis] }, d.Themes[axis], func(value string) {
						x.theme[axis] = value
						if axis == x.axis {
							x.mode = value
						}
					})
				})
			}
		})
		if !x.exporting {
			ui.Row().Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
				ui.Column().Style(style.Grow(1), style.Gap(4)).Children(func() {
					components.Text("Mode axis").Style(style.FontSize(12))
					components.TextBox(bound(func() string { return x.axis }, func(v string) { x.axis = v }), components.TextBoxOptions{}).Label("Import mode axis").Style(style.Width(style.Fill))
				})
				ui.Column().Style(style.Grow(1), style.Gap(4)).Children(func() {
					components.Text("Destination mode").Style(style.FontSize(12))
					components.TextBox(bound(func() string { return x.mode }, func(v string) { x.mode = v }), components.TextBoxOptions{}).Label("Import destination mode").Style(style.Width(style.Fill))
				})
			})
			components.Text("Name an existing mode to update it, or a new mode to copy current values before importing. Top-level groups are token groups, not modes.").Style(style.FontSize(12), style.TextColor(appPalette().muted))
		}
	}
	if x.plan != nil {
		components.Text(fmt.Sprintf("%d supported tokens · %d skipped tokens · %d diagnostics", len(x.plan.Tokens), x.plan.Skipped, len(x.plan.Diagnostics))).Style(style.FontWeight(style.Bold))
		ui.ScrollView().Key("token-exchange-report").Label("Token conversion preview").Style(style.Width(style.Fill), style.Height(180)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
				for _, diagnostic := range x.plan.Diagnostics {
					components.Text(diagnostic.Path+": "+diagnostic.Message).Style(style.FontSize(12), style.TextColor(style.Palette.Warning))
				}
				for _, name := range slices.Sorted(maps.Keys(x.plan.Tokens)) {
					entry := x.plan.Tokens[name]
					components.Text(name + " · " + entry.DTCGType).Style(style.FontSize(12))
				}
			})
		})
		if x.exporting {
			components.Text("Export contains one selected mode. Reported omissions make this a partial export, not a lossless library backup. sRGB and alpha use 8-bit channels (maximum rounding error 1/510).").Style(style.FontSize(12), style.TextColor(appPalette().muted))
		}
	}
	if x.err != "" {
		components.Text(x.err).Style(style.TextColor(style.Palette.Danger))
	}
	ui.Row().Style(style.Width(style.Fill), style.Justify(style.End), style.Gap(10)).Children(func() {
		components.Button("Cancel", components.ButtonSecondary).Disabled(live(func() bool { return x.busy })).OnClick(func() { x.open = false })
		action := "Import tokens"
		if x.exporting {
			action = "Save token JSON"
			if x.plan != nil && len(x.plan.Diagnostics) > 0 {
				action = "Save supported tokens"
			}
		} else if x.plan != nil && len(x.plan.Diagnostics) > 0 {
			action = "Import supported tokens"
		}
		disabled := func() bool {
			return x.busy || x.plan == nil || len(x.plan.Tokens) == 0 || !x.exporting && (strings.TrimSpace(x.axis) == "" || strings.TrimSpace(x.mode) == "" || x.destination == "New system" && strings.TrimSpace(x.title) == "")
		}
		components.Button(action, components.ButtonPrimary).Disabled(live(disabled)).OnClick(func() {
			if x.exporting {
				a.saveTokenExport()
			} else {
				a.acceptTokenImport()
			}
		})
	})
}

func openTokenSystemSession(path string) (*session.Session, error) {
	if target := appTools.Session(path); target != nil {
		return target, nil
	}
	if _, err := docs.Open(path); err != nil {
		return nil, fmt.Errorf("open design %s: %w", path, err)
	}
	if target := appTools.Session(path); target != nil {
		return target, nil
	}
	return nil, errors.New("design system session did not open")
}

func (a *editorApp) acceptTokenImport() {
	x := &a.tokenExchange
	if x.source == nil || x.plan == nil || len(x.plan.Tokens) == 0 {
		return
	}
	target := x.target
	if x.destination == "New system" {
		path := ""
		var err error
		if a.activeProject() == nil {
			path, err = mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.win, Title: "Create imported design system", DefaultPath: strings.TrimSpace(x.title) + docpath.LibraryExt})
			if errors.Is(err, mygo.ErrCanceled) || path == "" {
				return
			}
		}
		if err != nil {
			x.err = err.Error()
			return
		}
		path, err = writeTokenSystem(a.activeProject(), x.title, path)
		if err != nil {
			x.err = err.Error()
			return
		}
		target, err = openTokenSystemSession(path)
		if err != nil {
			x.err = err.Error()
			return
		}
	} else if x.targetPath != "" {
		var err error
		target, err = openTokenSystemSession(x.targetPath)
		if err != nil {
			x.err = err.Error()
			return
		}
	}
	if target == nil {
		x.err = "Choose a design system destination."
		return
	}
	plan := ble.PlanTokenImport(target.Doc, x.source)
	if !reflect.DeepEqual(plan, x.plan) {
		x.target, x.destination, x.plan = target, "Current system", plan
		x.err = "The destination changed. Review the refreshed preview before importing."
		return
	}
	theme := ble.Theme{}
	for axis := range target.Doc.Themes {
		theme[axis] = x.theme[axis]
		if theme[axis] == "" && len(target.Doc.Themes[axis]) > 0 {
			theme[axis] = target.Doc.Themes[axis][0]
		}
	}
	theme[strings.TrimSpace(x.axis)] = strings.TrimSpace(x.mode)
	result, err := target.WS.ImportDesignTokens(x.source, theme, x.theme)
	if err != nil {
		x.err = err.Error()
		return
	}
	target.Redraw()
	a.cv.Status = fmt.Sprintf("Imported %d tokens; skipped %d. Source JSON unchanged.", len(result.Tokens), result.Skipped)
	x.open = false
}

func (a *editorApp) saveTokenExport() {
	x := &a.tokenExchange
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.win, Title: "Export token JSON", DefaultPath: "design.tokens.json"})
	if errors.Is(err, mygo.ErrCanceled) || path == "" {
		return
	}
	if err != nil {
		x.err = err.Error()
		return
	}
	data := append([]byte(nil), x.data...)
	x.busy = true
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("editorApp.saveTokenExport", "editor")
		err := writeTokenExport(path, data)
		update(a.win, func() {
			x.busy = false
			if err != nil {
				x.err = err.Error()
				return
			}
			x.open = false
			a.cv.Status = "Exported supported tokens to " + filepath.Base(path)
		})
	}()
}

func writeTokenSystem(p *projects.Project, title, path string) (string, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return "", errors.New("design system name is required")
	}
	data, err := ble.NewDesignSystem(title).Bytes()
	if err != nil {
		return "", err
	}
	if p != nil {
		return projects.WriteProjectDesign(*p, title+docpath.LibraryExt, data)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // G304: writes a new file at a validated project path
	if err != nil {
		return "", fmt.Errorf("create design system file: %w", err)
	}
	_, err = file.Write(data)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return path, nil
}

// Replace only after a complete write so an export failure keeps the previous file.
func writeTokenExport(path string, data []byte) error {
	return atomicfile.WriteFile(path, data, 0o600)
}
