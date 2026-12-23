package editor

// projects_chrome.go: what Home and the sidebar share about projects: their
// colours and avatars, and adding one by its folder.

import (
	"blueline/internal/projects"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// projectColors are the design system's color.project.1–8, dark then light.
var projectColors = [8][2]style.Color{
	{style.Hex("#4C7DFF"), style.Hex("#2F5FE8")},
	{style.Hex("#8B5CF6"), style.Hex("#7C3AED")},
	{style.Hex("#DB4F95"), style.Hex("#C2337A")},
	{style.Hex("#E0693A"), style.Hex("#C2541F")},
	{style.Hex("#B8860B"), style.Hex("#9A6B00")},
	{style.Hex("#2E9E62"), style.Hex("#15803D")},
	{style.Hex("#1F9488"), style.Hex("#0F766E")},
	{style.Hex("#2B8FCC"), style.Hex("#0369A1")},
}

// projectColorIndex picks a project's colour, color.project.1–8, from its
// name: djb2 of the lowercase name, so a name has the same colour on every
// machine.
func projectColorIndex(name string) int {
	var h uint32 = 5381
	for _, r := range strings.ToLower(name) {
		h = h*33 + uint32(r) //nolint:gosec // a rune from ranging over a string is a valid, non-negative code point
	}
	return int(h%8) + 1
}

func projectColor(name string) style.Color {
	pair := projectColors[projectColorIndex(name)-1]
	return style.LightDark(pair[1], pair[0])
}

// projectInk is color.project.on, the initials on a project's colour.
func projectInk() style.Color {
	return style.LightDark(style.Hex("#FFFFFF"), style.Hex("#0E0E10"))
}

// projectAvatar is a project's initials on its colour, in a square of size.
func projectAvatar(name string, size, radius, fontSize float32) {
	ui.Row().Style(style.Width(size), style.Height(size), style.NoShrink(true), style.Radius(radius), style.Background(projectColor(name)), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		components.Text(monogram(name)).Style(style.FontSize(fontSize), style.FontWeight(600), style.TextColor(projectInk()))
	})
}

// revealLabel names showing a file in the platform's file manager.
func revealLabel() string {
	switch runtime.GOOS {
	case "darwin":
		return "Show in Finder"
	case "windows":
		return "Show in Explorer"
	}
	return "Show in Files"
}

// addProject asks for a project folder and adds it.
func (w *editorWindow) addProject() {
	if path := chooseFolder(w.win, "Open project folder"); path != "" {
		reportError(w.addFolder(path))
	}
}

// addFolder adds the folder at path to the projects, when it is new, and to
// the sidebar. The view stays as it is and no design is made.
func (w *editorWindow) addFolder(path string) error {
	registered, err := projects.Load()
	if err != nil {
		return fmt.Errorf("add project: %w", err)
	}
	registered, i, err := projects.Register(registered, filepath.Base(path), path)
	if err != nil {
		return fmt.Errorf("add project: %w", err)
	}
	s := w.openSpace(canonicalProject(registered[i]), registered[i].Name)
	s.remember()
	w.dash.reload()
	w.dash.clearProjectSearch() // it is listed first, on the first page
	w.revealInSidebar(s.key, "")
	return nil
}

// chooseFolder asks for a folder, "" when the person cancels.
func chooseFolder(parent *mygo.Window, title string) string {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: parent, Title: title, Directory: true})
	if err != nil {
		if !errors.Is(err, mygo.ErrCanceled) {
			reportError(err)
		}
		return ""
	}
	if len(paths) == 0 {
		return ""
	}
	return paths[0]
}

func shortcutHint() string {
	if runtime.GOOS == "darwin" {
		return "⌘"
	}
	return "Ctrl+"
}
