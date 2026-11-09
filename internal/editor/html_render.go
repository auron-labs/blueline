package editor

// html_render.go: writes the htmlElem tree as the files of an HTML export.
// One style model feeds every combination of mode (plain CSS or Tailwind),
// assets (embedded or copied) and scaffold (one file or a project folder).

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// HTML export modes, asset handling and scaffolds.
const (
	htmlPlain         = "plain"
	htmlTailwind      = "tailwind"
	htmlReact         = "react"
	htmlReactTailwind = "react-tailwind"
	assetsEmbed       = "embed"
	assetsFiles       = "files"
	scaffoldSingle    = "single"
	scaffoldProject   = "project"
)

// tailwindCDN is Tailwind CSS v4's in-browser build, which compiles the
// utilities used by a page without a build step.
const tailwindCDN = "https://cdn.jsdelivr.net/npm/@tailwindcss/browser@4"

// htmlOptions chooses how a design becomes HTML.
type htmlOptions struct {
	Mode     string // htmlPlain, htmlTailwind, htmlReact or htmlReactTailwind
	Assets   string // assetsEmbed or assetsFiles
	Scaffold string // scaffoldSingle or scaffoldProject
}

// defaultHTMLOptions is a self-contained file of plain CSS.
func defaultHTMLOptions() htmlOptions {
	return htmlOptions{Mode: htmlPlain, Assets: assetsEmbed, Scaffold: scaffoldSingle}
}

// withDefaults fills unset options and rejects unknown ones.
func (o htmlOptions) withDefaults() (htmlOptions, error) {
	def := defaultHTMLOptions()
	for _, f := range []struct {
		name  string
		value *string
		def   string
		valid []string
	}{
		{"html mode", &o.Mode, def.Mode, []string{htmlPlain, htmlTailwind, htmlReact, htmlReactTailwind}},
		{"assets", &o.Assets, def.Assets, []string{assetsEmbed, assetsFiles}},
		{"scaffold", &o.Scaffold, def.Scaffold, []string{scaffoldSingle, scaffoldProject}},
	} {
		if *f.value == "" {
			*f.value = f.def
		}
		if !slices.Contains(f.valid, *f.value) {
			return o, fmt.Errorf("unknown %s %q (use %s)", f.name, *f.value, strings.Join(f.valid, " or "))
		}
	}
	if isReactMode(o.Mode) && o.Scaffold == scaffoldProject {
		return o, fmt.Errorf("%s export is a single file; use the single scaffold", o.Mode)
	}
	return o, nil
}

// htmlExport is an export before it is written: files by path relative to the
// output folder, and anything the person should know about.
type htmlExport struct {
	Files    map[string][]byte
	Warnings []string
}

// indexFile is the page; styleFile, tailwindInput and packageFile are the
// other files of a project scaffold.
const (
	indexFile     = "index.html"
	styleFile     = "styles.css"
	tailwindInput = "input.css"
	packageFile   = "package.json"
)

// buildHTML renders the selection (the whole design when nothing is
// selected) into the files for opts.
func (s *session) buildHTML(opts htmlOptions) (*htmlExport, error) {
	opts, err := opts.withDefaults()
	if err != nil {
		return nil, err
	}
	if isReactMode(opts.Mode) {
		return s.buildReact(opts)
	}
	box, _ := s.exportBox()
	roots := s.selectionRoots()
	b := &htmlBuilder{s: s, tokens: newHTMLTokens(s.doc), assets: newHTMLAssets(opts.Assets == assetsEmbed)}
	page := b.build(box, roots)

	out := &htmlExport{Files: map[string][]byte{}}
	if opts.Mode == htmlTailwind {
		b.writeTailwind(out, page, opts)
	} else {
		b.writePlain(out, page, opts)
	}
	for name, data := range b.assets.files {
		out.Files[name] = data
	}
	out.Warnings = b.assets.warnings
	return out, nil
}

// plainReset is the minimum a plain stylesheet needs for boxes to size as the
// design lays them out.
const plainReset = "*,::before,::after{box-sizing:border-box}\nhtml,body{margin:0}\nsvg,img{display:block}\n"

// writePlain writes the plain CSS forms: inline styles in one file, or
// class rules in styles.css.
func (b *htmlBuilder) writePlain(out *htmlExport, page *htmlElem, opts htmlOptions) {
	if opts.Scaffold == scaffoldSingle {
		body := renderElem(page, inlineStyler{})
		out.Files[indexFile] = []byte(htmlPage(`<style>`+"\n"+plainReset+b.tokens.rootCSS()+"</style>", body))
		return
	}
	classes := &classStyler{names: map[string]string{}}
	body := renderElem(page, classes)
	out.Files[indexFile] = []byte(htmlPage(`<link rel="stylesheet" href="`+styleFile+`">`, body))
	out.Files[styleFile] = []byte(plainReset + b.tokens.rootCSS() + classes.css())
}

// writeTailwind writes Tailwind utility classes, with the tokens as a v4
// @theme: a play-CDN page in one file, or a project whose styles.css holds
// the utilities Tailwind would generate for the page.
func (b *htmlBuilder) writeTailwind(out *htmlExport, page *htmlElem, opts htmlOptions) {
	rules := map[string]cssDecl{}
	body := renderElem(page, tailwindStyler{rules: rules})
	if opts.Scaffold == scaffoldSingle {
		head := `<script src="` + tailwindCDN + `"></script>` + "\n" +
			`<style type="text/tailwindcss">` + "\n" + b.tokens.themeCSS() + "</style>"
		out.Files[indexFile] = []byte(htmlPage(head, body))
		return
	}
	out.Files[indexFile] = []byte(htmlPage(`<link rel="stylesheet" href="`+styleFile+`">`, body))
	out.Files[styleFile] = []byte("/* Utilities for index.html, as Tailwind generates them. `npm install && npm run build` replaces this file with Tailwind's own output. */\n" +
		plainReset + b.tokens.rootCSS() + twStylesheet(rules))
	out.Files[tailwindInput] = []byte("@import \"tailwindcss\";\n\n" + b.tokens.themeCSS())
	out.Files[packageFile] = []byte(tailwindPackageJSON)
}

// tailwindPackageJSON builds styles.css from input.css; nothing is installed
// by the export.
const tailwindPackageJSON = `{
  "private": true,
  "scripts": {
    "build": "tailwindcss -i input.css -o styles.css",
    "watch": "tailwindcss -i input.css -o styles.css --watch"
  },
  "devDependencies": {
    "@tailwindcss/cli": "^4.0.0",
    "tailwindcss": "^4.0.0"
  }
}
`

// htmlPage wraps a body in a document.
func htmlPage(head, body string) string {
	return "<!doctype html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\">\n" +
		"<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n" +
		"<title>penpoc export</title>\n" + head + "\n</head>\n<body>\n" + body + "</body>\n</html>\n"
}

// styler turns an element's declarations into its attribute.
type styler interface {
	attr(decls []cssDecl) string
}

// inlineStyler writes declarations as a style attribute.
type inlineStyler struct{}

func (inlineStyler) attr(decls []cssDecl) string {
	var b strings.Builder
	for _, d := range decls {
		b.WriteString(d.Prop + ":" + d.Value + ";")
	}
	return attrString("style", b.String())
}

// classStyler gives each distinct set of declarations a class.
type classStyler struct {
	names map[string]string
	order []string
	sets  [][]cssDecl
}

func (c *classStyler) attr(decls []cssDecl) string {
	var key strings.Builder
	for _, d := range decls {
		key.WriteString(d.Prop + ":" + d.Value + ";")
	}
	name, ok := c.names[key.String()]
	if !ok {
		name = fmt.Sprintf("n%d", len(c.names)+1)
		c.names[key.String()] = name
		c.order = append(c.order, name)
		c.sets = append(c.sets, decls)
	}
	return attrString("class", name)
}

func (c *classStyler) css() string {
	var b strings.Builder
	for i, name := range c.order {
		b.WriteString("." + name + "{")
		for _, d := range c.sets[i] {
			b.WriteString(d.Prop + ":" + d.Value + ";")
		}
		b.WriteString("}\n")
	}
	return b.String()
}

// tailwindStyler writes declarations as utility classes.
type tailwindStyler struct{ rules map[string]cssDecl }

func (t tailwindStyler) attr(decls []cssDecl) string {
	return attrString("class", twClasses(decls, t.rules))
}

func attrString(name, value string) string {
	if value == "" {
		return ""
	}
	return " " + name + `="` + xmlEscape(value) + `"`
}

// renderElem writes an element and its children, one element per line.
func renderElem(root *htmlElem, st styler) string {
	var b strings.Builder
	writeElem(&b, root, st, 0)
	return b.String()
}

func writeElem(b *strings.Builder, el *htmlElem, st styler, depth int) {
	indent := strings.Repeat("  ", depth)
	b.WriteString(indent + "<" + el.Tag)
	for _, a := range el.Attrs {
		b.WriteString(" " + a[0] + `="` + xmlEscape(a[1]) + `"`)
	}
	b.WriteString(st.attr(el.Decls) + ">")
	if el.Tag == "img" {
		b.WriteString("\n")
		return
	}
	switch {
	case len(el.Children) > 0:
		b.WriteString("\n")
		for _, k := range el.Children {
			writeElem(b, k, st, depth+1)
		}
		b.WriteString(indent)
	default:
		b.WriteString(el.Text + el.Inner)
	}
	b.WriteString("</" + el.Tag + ">\n")
}

// ExportHTML writes the selection as one self-contained HTML file of plain
// CSS with images embedded, or the whole design when nothing is selected.
func (s *session) ExportHTML(path string) error {
	_, err := s.ExportHTMLAs(path, defaultHTMLOptions())
	return err
}

// ExportHTMLAs writes the export for opts and returns what the person should
// know about it. A single-file scaffold writes the page to path and any
// copied images to an assets folder beside it; a project scaffold writes the
// folder path.
func (s *session) ExportHTMLAs(path string, opts htmlOptions) ([]string, error) {
	export, err := s.buildHTML(opts)
	if err != nil {
		return nil, err
	}
	opts, _ = opts.withDefaults()
	dir := path
	if opts.Scaffold == scaffoldSingle {
		dir = filepath.Dir(path)
	}
	names := make([]string, 0, len(export.Files))
	for name := range export.Files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		target := filepath.Join(dir, filepath.FromSlash(name))
		if opts.Scaffold == scaffoldSingle && (name == indexFile || name == componentFile) {
			target = path
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(target, export.Files[name], 0o644); err != nil {
			return nil, err
		}
	}
	return export.Warnings, nil
}

// selectionHTML renders the selection as a self-contained HTML document with
// embedded images, for the clipboard.
func (s *session) selectionHTML() string {
	export, err := s.buildHTML(defaultHTMLOptions())
	if err != nil {
		return ""
	}
	return string(export.Files[indexFile])
}

// selectionReact renders the selection as TSX components for the clipboard,
// with images embedded.
func (s *session) selectionReact(mode string) (string, error) {
	export, err := s.buildHTML(htmlOptions{Mode: mode})
	if err != nil {
		return "", err
	}
	return string(export.Files[componentFile]), nil
}
