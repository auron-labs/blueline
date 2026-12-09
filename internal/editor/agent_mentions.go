package editor

// agent_mentions.go lets a person reference a project file or design from the
// message by typing "@". The choice is written into the message as @path; when
// the request is sent, files still named there go with it as attachments and
// designs are listed for the agent to open.

import (
	"blueline/internal/projects"
	"blueline/internal/toolhost"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/auron-labs/mygo/onevra/components"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

const (
	maxMentionRows    = 8
	maxMentionFiles   = 5000
	maxMentionVisited = 20000
)

// mentionCandidate is something the @ menu offers. rel is its slash-separated
// path from the folder the agent works in, which is what the message carries.
type mentionCandidate struct{ rel, path string }

// promptEdit replaces a range of the message once the message field is built
// again: the @word being completed, or the marker a list item continues with.
type promptEdit struct {
	start, end int // runes
	text       string
}

// mentionAt finds the @word that ends at caret (a rune offset): where it
// starts and what follows the "@". The @ must begin the message or follow
// whitespace, so addresses such as a@b do not open the menu.
func mentionAt(prompt string, caret int) (start int, query string, ok bool) {
	runes := []rune(prompt)
	caret = min(max(caret, 0), len(runes))
	for i := caret - 1; i >= 0; i-- {
		switch {
		case unicode.IsSpace(runes[i]):
			return 0, "", false
		case runes[i] == '@':
			if i > 0 && !unicode.IsSpace(runes[i-1]) {
				return 0, "", false
			}
			return i, string(runes[i+1 : caret]), true
		}
	}
	return 0, "", false
}

func (p *agentPanel) mentionQuery() (start int, query string, ok bool) {
	if p.running || p.prompt == p.mentionDismissed {
		return 0, "", false
	}
	return mentionAt(p.prompt, p.caret)
}

// mentionCandidates lists the project's designs, then the files in the folder
// the agent works in. Hidden folders, node_modules and designs (which are
// listed first, from the project) are skipped, and the walk is bounded.
func mentionCandidates(root string, project *projects.Project) []mentionCandidate {
	var list []mentionCandidate
	add := func(path string) {
		if rel, err := filepath.Rel(root, path); err == nil {
			list = append(list, mentionCandidate{rel: filepath.ToSlash(rel), path: path})
		}
	}
	if project != nil {
		designs, _ := projects.DiscoverDesigns(*project)
		for _, d := range designs {
			add(d.Path)
		}
	}
	visited := 0
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return fs.SkipDir
		}
		name := entry.Name()
		if entry.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") || name == "node_modules") {
				return fs.SkipDir
			}
			return nil
		}
		if visited++; visited > maxMentionVisited || len(list) >= maxMentionFiles {
			return fs.SkipAll
		}
		if strings.EqualFold(filepath.Ext(name), ".ble") || !entry.Type().IsRegular() {
			return nil
		}
		add(path)
		return nil
	})
	return list
}

func (a *editorApp) mentionChoices(query string) []mentionCandidate {
	query = strings.ToLower(query)
	var choices []mentionCandidate
	for _, c := range a.panel().mentionFiles {
		if strings.Contains(strings.ToLower(c.rel), query) {
			choices = append(choices, c)
			if len(choices) == maxMentionRows {
				break
			}
		}
	}
	return choices
}

func (a *editorApp) mentionMenuOpen() bool {
	_, _, ok := a.panel().mentionQuery()
	return ok
}

func (a *editorApp) chooseMention(c mentionCandidate) {
	p := a.panel()
	start, query, ok := p.mentionQuery()
	if !ok {
		return
	}
	p.completion = &promptEdit{start: start, end: start + 1 + len([]rune(query)), text: "@" + c.rel + " "}
	if !slices.Contains(p.mentions, c.rel) {
		p.mentions = append(p.mentions, c.rel)
	}
	p.mentionIndex = 0
}

func (a *editorApp) mentionMenuKey(k ui.TextKey) bool {
	p := a.panel()
	_, query, ok := p.mentionQuery()
	if !ok {
		return false
	}
	choices := a.mentionChoices(query)
	switch k.Key { //nolint:exhaustive // every other key types into the message
	case ui.KeyDown:
		p.mentionIndex = min(p.mentionIndex+1, len(choices)-1)
	case ui.KeyUp:
		p.mentionIndex = max(p.mentionIndex-1, 0)
	case ui.KeyEnter:
		if k.Mods != 0 || len(choices) == 0 {
			return false
		}
		a.chooseMention(choices[min(p.mentionIndex, len(choices)-1)])
	case ui.KeyEscape:
		p.mentionDismissed, p.mentionIndex = p.prompt, 0
	default:
		return false
	}
	return true
}

// pickerKey is what a picker menu below the composer shows: the text it
// filters by and the highlighted row. The menu is made anew when it changes.
type pickerKey struct {
	query string
	index int
	items string
}

func (a *editorApp) mentionMenuView(colors agentPalette) {
	p := a.panel()
	menu := ui.Column().Key("mention-menu").Style(s.Width(s.Fill), s.Padding(6), s.Gap(2), s.Radius(10), s.BorderWidth(1), s.BorderColor(colors.outline), s.Background(colors.raised))
	menu.OnShortcut(0, ui.KeyEscape, func() { p.mentionDismissed = p.prompt })
	menu.Children(func() {
		key := live(func() pickerKey {
			_, query, _ := p.mentionQuery()
			p.mentionIndex = max(0, min(p.mentionIndex, len(a.mentionChoices(query))-1))
			return pickerKey{query: query, index: p.mentionIndex}
		})
		ui.DynamicOn(key, func(k pickerKey) {
			choices := a.mentionChoices(k.query)
			for i, choice := range choices {
				row := components.Button(choice.rel, components.ButtonGhost).Key("mention-"+choice.rel).Style(s.Width(s.Fill), s.TextAlign(s.Start)).Label("Reference " + choice.rel)
				if i == k.index {
					row.Style(s.Background(colors.line))
				}
				row.OnClick(func() { a.chooseMention(choice) })
			}
			if len(choices) == 0 {
				components.Text("No files or designs match.").Style(s.FontSize(12), s.TextColor(colors.muted))
			}
		})
	})
}

// referencedMentions resolves the @paths the request still names. Files come
// back as attachments, read when the request is sent; designs as paths. A file
// the person already attached is not attached twice.
func referencedMentions(root string, mentions []string, request string, attached []toolhost.Attachment) (files []toolhost.Attachment, designs []string) {
	for _, rel := range mentions {
		if !strings.Contains(request, "@"+rel) {
			continue
		}
		path := filepath.Join(root, filepath.FromSlash(rel))
		switch {
		case strings.EqualFold(filepath.Ext(path), ".ble"):
			designs = append(designs, path)
		case !slices.ContainsFunc(attached, func(a toolhost.Attachment) bool { return a.Path == path }):
			files = append(files, toolhost.Attachment{Path: path})
		}
	}
	return files, designs
}

// designReferences is the prompt section naming the designs a request references.
func designReferences(designs []string) string {
	if len(designs) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\nDesigns the user referenced with @ in this request. Open one with open_design, or pass its path as filePath:\n")
	for _, path := range designs {
		b.WriteString("- " + path + "\n")
	}
	return b.String()
}
