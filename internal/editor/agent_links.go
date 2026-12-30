package editor

// agent_links.go makes the design files named in the agent chat clickable.
// Names are matched against the project's designs rather than guessed from
// the text, since file names contain spaces: "My Project File.ble" is one name.

import (
	"blueline/internal/docpath"
	"blueline/internal/projects"
	"net/url"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/auron-labs/mygo/ui"
	"github.com/auron-labs/mygo/ui/markdown"
)

const designLinkScheme = "design:"

// agentMarkdownOptions renders chat text at 13pt. Its selection belongs to the
// transcript, so text can be selected across messages. Links to designs open
// them in the editor; other links open only when they are safe to hand to the
// system. designs is read as text is shown.
func (a *editorApp) agentMarkdownOptions(designs func() []projects.Design) *markdown.Options {
	c := ui.Current()
	return &markdown.Options{
		ShareSelection: true,
		Theme:          &markdown.Theme{FontSize: 13},
		CodeLink: func(code string) (string, bool) {
			d, ok := designNamed(designs(), code)
			return designLinkScheme + url.PathEscape(d.RelPath()), ok
		},
		OnLink: func(dest string) bool {
			if d, ok := designForLink(a.nav.designs, dest); ok {
				a.openNavigationDocument(d.Path)
			} else if ui.SafeToOpen(dest) {
				c.OpenURL(dest)
			}
			// Other links stay closed: the view must not follow them itself.
			return true
		},
	}
}

// designNamed finds the design called name: its path inside .blueline, else
// its file name.
func designNamed(designs []projects.Design, name string) (projects.Design, bool) {
	i := slices.IndexFunc(designs, func(d projects.Design) bool { return strings.EqualFold(d.RelPath(), name) })
	if i < 0 {
		i = slices.IndexFunc(designs, func(d projects.Design) bool { return strings.EqualFold(filepath.Base(d.Path), name) })
	}
	if i < 0 {
		return projects.Design{}, false
	}
	return designs[i], true
}

// designForLink finds the design a link points at: one made by linkDesigns,
// or a path the agent wrote itself, which is matched by its path inside
// .blueline, else its file name.
func designForLink(designs []projects.Design, dest string) (projects.Design, bool) {
	name, ok := strings.CutPrefix(dest, designLinkScheme)
	if !ok {
		name = dest
	}
	name, err := url.PathUnescape(name)
	if err != nil {
		return projects.Design{}, false
	}
	name = filepath.ToSlash(name)
	if i := strings.LastIndex(name, docpath.DesignDirName+"/"); i >= 0 {
		name = name[i+len(docpath.DesignDirName)+1:]
	}
	if d, ok := designNamed(designs, name); ok {
		return d, true
	}
	return designNamed(designs, path.Base(name))
}

// linkDesigns turns each design file named in text into a Markdown link and
// reports whether it found any. Code is left alone, as are names the author
// already linked. With plain set, text is not Markdown (a person's message):
// everything else is escaped so it shows as typed.
func linkDesigns(text string, designs []projects.Design, plain bool) (string, bool) {
	names := make([]string, 0, len(designs))
	for _, d := range designs {
		names = append(names, d.RelPath())
		if d.Folder != "" {
			names = append(names, filepath.Base(d.Path))
		}
	}
	// Longest first, so "Home.lib.ble" is not taken for "Home.ble"'s neighbour "lib.ble".
	slices.SortFunc(names, func(x, y string) int { return len(y) - len(x) })

	const folder = docpath.DesignDirName + "/"
	var out strings.Builder
	found := false
	literal := func(s string) {
		if plain {
			s = escapeMarkdown(s)
		}
		out.WriteString(s)
	}
	for i := 0; i < len(text); {
		if !plain && text[i] == '`' {
			// A code span or fence ends at a backtick run as long as the one that opened it.
			n := len(text[i:]) - len(strings.TrimLeft(text[i:], "`"))
			end := len(text)
			if k := strings.Index(text[i+n:], strings.Repeat("`", n)); k >= 0 {
				end = i + n + k + n
			}
			out.WriteString(text[i:end])
			i = end
			continue
		}
		r, size := utf8.DecodeRuneInString(text[i:])
		if n := matchDesign(text, i, names, folder); n > 0 {
			name := strings.TrimPrefix(text[i:i+n], folder)
			out.WriteString("[" + escapeMarkdown(text[i:i+n]) + "](" + designLinkScheme + url.PathEscape(name) + ")")
			found = true
			i += n
			continue
		}
		literal(string(r))
		i += size
	}
	return out.String(), found
}

// matchDesign returns the length of the design file name at text[i:], with
// its ".blueline/" folder when written, or 0. The name must stand alone: not
// the tail of a longer word or path, not inside a link's text or address.
func matchDesign(text string, i int, names []string, folder string) int {
	if i > 0 {
		prev, _ := utf8.DecodeLastRuneInString(text[:i])
		if unicode.IsLetter(prev) || unicode.IsDigit(prev) || strings.ContainsRune("_-/.[", prev) || strings.HasSuffix(text[:i], "](") {
			return 0
		}
	}
	start := i
	if strings.HasPrefix(text[i:], folder) {
		i += len(folder)
	}
	for _, name := range names {
		end := i + len(name)
		if end > len(text) || !strings.EqualFold(text[i:end], name) {
			continue
		}
		if next, _ := utf8.DecodeRuneInString(text[end:]); unicode.IsLetter(next) || unicode.IsDigit(next) || next == '_' || next == ']' {
			continue
		}
		return end - start
	}
	return 0
}

// escapeMarkdown makes s show as written: punctuation is escaped and line
// breaks kept.
func escapeMarkdown(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n':
			b.WriteString("\\\n")
		case r < utf8.RuneSelf && unicode.IsPunct(r) || r == '`' || r == '|' || r == '<' || r == '>' || r == '$' || r == '+' || r == '=' || r == '~' || r == '^':
			b.WriteByte('\\')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
