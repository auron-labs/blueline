// Package markup writes a laid-out design as HTML, React components or SVG.
package markup

// files.go: writes the htmlElem tree as the files of an HTML export.
// One style model feeds every combination of mode (plain CSS or Tailwind),
// assets (embedded or copied) and scaffold (one file or a project folder).

import (
	"blueline/internal/ble"
	"blueline/internal/icons"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Export modes: the stylesheet language and component format.
const (
	ModePlain         = "plain"
	ModeTailwind      = "tailwind"
	ModeReact         = "react"
	ModeReactTailwind = "react-tailwind"
	// AssetsEmbed inlines images as data URIs; AssetsFiles collects them.
	AssetsEmbed = "embed"
	AssetsFiles = "files"
	// ScaffoldSingle writes one self-contained file; ScaffoldProject writes a
	// folder with separate styles, assets and package files.
	ScaffoldSingle  = "single"
	ScaffoldProject = "project"
)

// tailwindCDN is Tailwind CSS v4's in-browser build, which compiles the
// utilities used by a page without a build step.
const tailwindCDN = "https://cdn.jsdelivr.net/npm/@tailwindcss/browser@4"

// Options selects the export's mode, asset handling and scaffold. Empty
// fields take plain, embed and single; a React mode exports a single file
// only.
type Options struct {
	Mode     string
	Assets   string
	Scaffold string
}

func defaultHTMLOptions() Options {
	return Options{Mode: ModePlain, Assets: AssetsEmbed, Scaffold: ScaffoldSingle}
}

func (o Options) withDefaults() (Options, error) {
	def := defaultHTMLOptions()
	for _, f := range []struct {
		name  string
		value *string
		def   string
		valid []string
	}{
		{"html mode", &o.Mode, def.Mode, []string{ModePlain, ModeTailwind, ModeReact, ModeReactTailwind}},
		{"assets", &o.Assets, def.Assets, []string{AssetsEmbed, AssetsFiles}},
		{"scaffold", &o.Scaffold, def.Scaffold, []string{ScaffoldSingle, ScaffoldProject}},
	} {
		if *f.value == "" {
			*f.value = f.def
		}
		if !slices.Contains(f.valid, *f.value) {
			return o, fmt.Errorf("unknown %s %q (use %s)", f.name, *f.value, strings.Join(f.valid, " or "))
		}
	}
	if IsReactMode(o.Mode) && o.Scaffold == ScaffoldProject {
		return o, fmt.Errorf("%s export is a single file; use the single scaffold", o.Mode)
	}
	return o, nil
}

// Result is an export before it is written: files by path relative to the
// output folder, and anything the person should know about.
type Result struct {
	Files    map[string][]byte
	Main     string // the page, or the component file: what a single-file scaffold writes to the chosen path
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

// Source is the part of a design an export reads: the document, its layout,
// the box the export covers and the layers it draws.
type Source struct {
	Doc    *ble.Document
	Layout *ble.LaidOut
	Box    ble.Rect
	Roots  []*ble.Expanded
	// AtOrigin makes an SVG's viewBox start at 0 0 instead of where Box is on
	// the canvas.
	AtOrigin bool
}

// Build renders src into the files of an export for opts: a Result whose
// Files map paths relative to the output folder.
func Build(src Source, opts Options) (*Result, error) {
	opts, err := opts.withDefaults()
	if err != nil {
		return nil, err
	}
	if IsReactMode(opts.Mode) {
		return buildReact(src, opts)
	}
	b := newBuilder(src, opts.Assets == AssetsEmbed)
	page := b.build(src.Box, src.Roots)

	out := &Result{Files: map[string][]byte{}, Main: indexFile}
	if opts.Mode == ModeTailwind {
		b.writeTailwind(out, page, opts)
	} else {
		b.writePlain(out, page, opts)
	}
	maps.Copy(out.Files, b.assets.files)
	out.Warnings = b.assets.warnings
	return out, nil
}

// plainReset is the minimum a plain stylesheet needs for boxes to size as the
// design lays them out.
const plainReset = "*,::before,::after{box-sizing:border-box}\nhtml,body{margin:0}\nsvg,img{display:block}\n"

// writePlain writes the plain CSS forms: inline styles in one file, or
// class rules in styles.css.
func (b *htmlBuilder) writePlain(out *Result, page *htmlElem, opts Options) {
	if opts.Scaffold == ScaffoldSingle {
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
func (b *htmlBuilder) writeTailwind(out *Result, page *htmlElem, opts Options) {
	rules := map[string]cssDecl{}
	body := renderElem(page, tailwindStyler{rules: rules})
	if opts.Scaffold == ScaffoldSingle {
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

func htmlPage(head, body string) string {
	return "<!doctype html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\">\n" +
		"<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n" +
		"<title>blueline export</title>\n" + head + "\n</head>\n<body>\n" + body + "</body>\n</html>\n"
}

type styler interface {
	attr(decls []cssDecl) string
}

type inlineStyler struct{}

func (inlineStyler) attr(decls []cssDecl) string {
	var b strings.Builder
	for _, d := range decls {
		b.WriteString(d.Prop + ":" + d.Value + ";")
	}
	return attrString("style", b.String())
}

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

type tailwindStyler struct{ rules map[string]cssDecl }

func (t tailwindStyler) attr(decls []cssDecl) string {
	return attrString("class", twClasses(decls, t.rules))
}

func attrString(name, value string) string {
	if value == "" {
		return ""
	}
	return " " + name + `="` + icons.EscapeXML(value) + `"`
}

func renderElem(root *htmlElem, st styler) string {
	var b strings.Builder
	writeElem(&b, root, st, 0)
	return b.String()
}

func writeElem(b *strings.Builder, el *htmlElem, st styler, depth int) {
	indent := strings.Repeat("  ", depth)
	b.WriteString(indent + "<" + el.Tag)
	for _, a := range el.Attrs {
		b.WriteString(" " + a[0] + `="` + icons.EscapeXML(a[1]) + `"`)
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
