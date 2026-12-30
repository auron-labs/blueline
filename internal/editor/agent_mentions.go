package editor

// agent_mentions.go lets a person reference a project file or design from the
// message by typing "@". The choice is written into the message as @path; when
// the request is sent, files still named there go with it as attachments and
// designs are listed for the agent to open.

import (
	"blueline/internal/docpath"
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
	if p.prompt == p.mentionDismissed {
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
		if docpath.IsDocument(name) || !entry.Type().IsRegular() {
			return nil
		}
		add(path)
		return nil
	})
	return list
}

// scanMentions reads what the @ menu offers, in the background. What was last
// read of the same folder shows until then.
func (a *editorApp) scanMentions(post func(func())) {
	p, root := a.panel(), a.agentWorkDir()
	if p.mentionRoot != root {
		p.mentionRoot, p.mentionFiles, p.mentionScanning = root, nil, false
	}
	if p.mentionScanning {
		return
	}
	p.mentionScanning = true
	var project *projects.Project
	if active := a.activeProject(); active != nil {
		read := *active
		project = &read
	}
	inBackground(post, "editorApp.scanMentions", func() func() {
		files := mentionCandidates(root, project)
		return func() {
			if p.mentionRoot == root {
				p.mentionFiles, p.mentionScanning = files, false
			}
		}
	})
}

// mentionsLoading reports whether the @ menu has nothing to offer yet.
func (p *agentPanel) mentionsLoading() bool { return p.mentionScanning && len(p.mentionFiles) == 0 }

func (p *agentPanel) mentionChoices(query string) []mentionCandidate {
	var choices []mentionCandidate
	for _, c := range p.mentionFiles {
		if matchesQuery(c.rel, query) {
			choices = append(choices, c)
			if len(choices) == maxMentionRows {
				break
			}
		}
	}
	return choices
}

func (p *agentPanel) mentionMenuOpen() bool {
	_, _, ok := p.mentionQuery()
	return ok
}

func (p *agentPanel) chooseMention(c mentionCandidate) {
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
	choices := a.panel().mentionChoices(query)
	if stepHighlight(k.Key, &p.mentionIndex, len(choices)) {
		return true
	}
	switch k.Key { //nolint:exhaustive // every other key types into the message
	case ui.KeyEnter:
		if k.Mods == 0 && p.mentionsLoading() {
			return true // the choice Enter makes is still being looked for
		}
		if k.Mods != 0 || len(choices) == 0 {
			return false
		}
		a.panel().chooseMention(choices[min(p.mentionIndex, len(choices)-1)])
	case ui.KeyEscape:
		p.mentionDismissed, p.mentionIndex = p.prompt, 0
	default:
		return false
	}
	return true
}

// stepHighlight moves a picker menu's highlight at *index among rows for the
// Up and Down keys, and reports whether key was one of them.
func stepHighlight(key ui.Key, index *int, rows int) bool {
	switch key { //nolint:exhaustive // only the keys that move the highlight
	case ui.KeyDown:
		*index = min(*index+1, rows-1)
	case ui.KeyUp:
		*index = max(*index-1, 0)
	default:
		return false
	}
	return true
}

// pickerKey is what a picker menu below the composer shows: the text it
// filters by, its rows and the highlighted one. The menu is made anew when it changes.
type pickerKey struct {
	query   string
	index   int
	items   string
	loading bool
}

func (a *editorApp) mentionMenuView(colors agentPalette) {
	p := a.panel()
	menu := ui.Column().Key("mention-menu").Style(s.Width(s.Fill), s.Padding(6), s.Gap(2), s.Radius(10), s.BorderWidth(1), s.BorderColor(colors.outline), s.Background(colors.raised))
	menu.OnShortcut(0, ui.KeyEscape, func() { p.mentionDismissed = p.prompt })
	menu.Children(func() {
		key := live(func() pickerKey {
			_, query, _ := p.mentionQuery()
			choices := p.mentionChoices(query)
			p.mentionIndex = max(0, min(p.mentionIndex, len(choices)-1))
			rows := make([]string, len(choices))
			for i, choice := range choices {
				rows[i] = choice.rel
			}
			return pickerKey{query: query, index: p.mentionIndex, items: strings.Join(rows, "\n"), loading: p.mentionsLoading()}
		})
		ui.DynamicOn(key, func(k pickerKey) {
			if k.loading {
				ui.Row().Style(s.Height(28), s.Padding(0, 6), s.Gap(8), s.Align(s.Center)).Children(func() {
					agentSpinner("Looking for files", 14)
					components.Text("Looking for files…").Style(s.FontSize(12), s.TextColor(colors.muted))
				})
				return
			}
			choices := a.panel().mentionChoices(k.query)
			for i, choice := range choices {
				row := components.Button(choice.rel, components.ButtonGhost).Key("mention-"+choice.rel).Style(s.Width(s.Fill), s.Justify(s.Start)).Label("Reference " + choice.rel)
				if i == k.index {
					row.Style(s.Background(colors.line))
				}
				row.OnClick(func() { a.panel().chooseMention(choice) })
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
		case docpath.IsDocument(path):
			designs = append(designs, path)
		case !slices.ContainsFunc(attached, func(a toolhost.Attachment) bool { return a.Path == path }):
			files = append(files, toolhost.Attachment{Path: path})
		}
	}
	return files, designs
}
