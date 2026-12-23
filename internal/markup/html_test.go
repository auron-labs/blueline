package markup

import (
	"blueline/internal/ble"
	"blueline/internal/icons"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func sourceOf(doc *ble.Document) Source {
	lo := doc.Layout(nil)
	box, _ := lo.Bounds()
	return Source{Doc: doc, Layout: lo, Box: box, Roots: lo.Roots}
}

// lucideHeartSVG is Iconify's lucide:heart, which testdata/design.ble draws.
const lucideHeartSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="1em" height="1em" viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M2 9.5a5.5 5.5 0 0 1 9.591-3.676a.56.56 0 0 0 .818 0A5.49 5.49 0 0 1 22 9.5c0 2.29-1.5 4-3 5.5l-5.492 5.313a2 2 0 0 1-3 .019L5 15c-1.5-1.5-3-3.2-3-5.5"/></svg>`

func htmlSource(t *testing.T) (Source, string) {
	t.Helper()
	if err := icons.StoreIconifySVG("lucide:heart", []byte(lucideHeartSVG)); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	photo, err := os.ReadFile(filepath.Join("testdata", "photo.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "photo.png"), photo, 0o644); err != nil { //nolint:gosec // G703: test writes fixtures under t.TempDir
		t.Fatal(err)
	}
	design, err := os.Open(filepath.Join("testdata", "design.ble"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = design.Close() }()
	doc, err := ble.Parse(design, dir)
	if err != nil {
		t.Fatal(err)
	}
	return sourceOf(doc), dir
}

func modelOf(src Source) *htmlElem {
	b := newBuilder(src, true)
	return b.build(src.Box, src.Roots)
}

func declsOf(el *htmlElem) map[string]string {
	m := map[string]string{}
	for _, d := range el.Decls {
		m[d.Prop] = d.Value
	}
	return m
}

func wantDecls(t *testing.T, what string, el *htmlElem, want map[string]string) {
	t.Helper()
	got := declsOf(el)
	for prop, v := range want {
		if got[prop] != v {
			t.Errorf("%s: %s = %q, want %q (all: %v)", what, prop, got[prop], v, got)
		}
	}
}

func TestHTMLStyleModel(t *testing.T) {
	src, _ := htmlSource(t)
	page := modelOf(src)
	board := page.Children[0]
	list, grad, photo, dark := board.Children[0], board.Children[1], board.Children[2], board.Children[3]

	wantDecls(t, "board", board, map[string]string{"position": "absolute", "left": "0px", "width": "400px", "background-color": "#F4F5F8"})
	wantDecls(t, "auto layout", list, map[string]string{
		"position": "absolute", "left": "10px", "top": "10px", "display": "flex", "flex-direction": "column",
		"gap": "8px", "justify-content": "center", "align-items": "flex-end",
		// The 2px stroke is drawn inside the padding edge, so padding gives up its width.
		"padding": "max(0px,calc(var(--space-md) - 2px))", "border-radius": "var(--radius-md)", "background-color": "var(--color-brand)",
		"border-style": "solid", "border-width": "2px", "border-color": "#202430", "opacity": "0.5",
		"box-shadow": "0px 4px 8px 1px rgba(0,0,0,0.251)",
	})
	if got := declsOf(list)["padding-top"]; got != "" {
		t.Errorf("uniform padding split into %q", got)
	}

	title, chip, icon, free := list.Children[0], list.Children[1], list.Children[2], list.Children[3]
	wantDecls(t, "fill text", title, map[string]string{
		"position": "relative", "flex": "", "align-self": "stretch", "font-size": "20px", "font-weight": "700",
		"font-family": "Inter,sans-serif", "letter-spacing": "0.5px", "line-height": "1.4", "text-align": "center",
		"color": "var(--color-accent)", "white-space": "nowrap",
	})
	if title.Text != "Hello &lt;b&gt;" {
		t.Errorf("text not escaped: %q", title.Text)
	}
	wantDecls(t, "fixed flow child", chip, map[string]string{"position": "relative", "width": "50px", "height": "20px", "flex-shrink": "0", "background-color": "#FF0000"})
	if icon.Tag != "svg" || !strings.Contains(icon.Inner, "<path") || declsOf(icon)["color"] != "#202430" {
		t.Errorf("icon not inlined: %+v", icon)
	}
	wantDecls(t, "absolute child in flex parent", free, map[string]string{"position": "absolute", "left": "118px", "top": "58px"})

	wantDecls(t, "gradient", grad, map[string]string{"background-image": "linear-gradient(270deg,#FF0000 0%,var(--color-brand) 100%)"})

	if len(photo.Children) != 2 || photo.Children[0].Tag != "img" || photo.Children[1].Tag != "div" {
		t.Fatalf("image fill should stack as layers: %+v", photo.Children)
	}
	wantDecls(t, "image layer", photo.Children[0], map[string]string{"object-fit": "cover", "position": "absolute"})
	if !strings.HasPrefix(photo.Children[0].Attrs[0][1], "data:image/png;base64,") {
		t.Errorf("embedded image src: %v", photo.Children[0].Attrs)
	}
	wantDecls(t, "paint above image", photo.Children[1], map[string]string{"background-color": "rgba(0,0,0,0.502)"})

	if got := dark.Attrs; len(got) != 1 || got[0] != [2]string{"data-mode", "Dark"} {
		t.Errorf("node theme not selected by attribute: %v", got)
	}
}

func TestTailwindClasses(t *testing.T) {
	src, _ := htmlSource(t)
	out, err := Build(src, Options{Mode: ModeTailwind})
	if err != nil {
		t.Fatal(err)
	}
	html := string(out.Files[indexFile])
	for _, class := range []string{
		"w-[200px]", "flex", "flex-col", "gap-[8px]", "justify-center", "items-end", "p-[max(0px,calc(var(--space-md)_-_2px))]",
		"rounded-md", "bg-brand", "text-accent", "self-stretch", "shrink-0", "border-solid", "border-[2px]",
		"text-[20px]", "font-[700]", "leading-[1.4]", "tracking-[0.5px]", "text-center", "opacity-[0.5]",
		"[box-shadow:0px_4px_8px_1px_rgba(0,0,0,0.251)]", "[background-image:linear-gradient(270deg,#FF0000_0%,var(--color-brand)_100%)]",
	} {
		if !strings.Contains(html, class) {
			t.Errorf("missing class %s", class)
		}
	}
	if strings.Contains(html, "style=") {
		t.Error("tailwind output carries inline styles")
	}
	if !strings.Contains(html, tailwindCDN) || !strings.Contains(html, `<style type="text/tailwindcss">`) {
		t.Error("single-file Tailwind page lacks the play script or its theme")
	}
	if !strings.Contains(html, "@theme static") || !strings.Contains(html, "--color-brand:#3366FF") {
		t.Errorf("theme missing tokens:\n%s", html[:600])
	}
}

func TestTokensStayBoundAcrossModes(t *testing.T) {
	src, _ := htmlSource(t)
	out, _ := Build(src, Options{})
	html := string(out.Files[indexFile])
	root := between(html, ":root{", "}")
	for _, want := range []string{"--color-brand:#3366FF", "--color-accent:var(--color-brand)", "--space-md:16px", "--radius-md:8px"} {
		if !strings.Contains(root, want) {
			t.Errorf(":root lacks %s:\n%s", want, root)
		}
	}
	dark := between(html, `[data-mode="Dark"]{`, "}")
	// The alias is redeclared with its target: a var() is substituted where it is declared.
	if !strings.Contains(dark, "--color-brand:#99BBFF") || !strings.Contains(dark, "--color-accent:var(--color-brand)") {
		t.Errorf("Dark block: %s", dark)
	}
	if strings.Contains(dark, "--space-md") {
		t.Errorf("Dark block repeats a token that does not change: %s", dark)
	}
}

func between(s, open, end string) string {
	_, after, ok := strings.Cut(s, open)
	if !ok {
		return ""
	}
	rest := after
	before0, _, ok0 := strings.Cut(rest, end)
	if !ok0 {
		return rest
	}
	return before0
}

func fileNames(out *Result) []string {
	names := make([]string, 0, len(out.Files))
	for name := range out.Files {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func TestHTMLScaffoldsAndAssets(t *testing.T) {
	src, dir := htmlSource(t)
	source, _ := os.ReadFile(filepath.Join(dir, "photo.png"))
	for _, c := range []struct {
		opts Options
		want string
	}{
		{Options{}, "index.html"},
		{Options{Assets: AssetsFiles}, "assets/photo.png index.html"},
		{Options{Scaffold: ScaffoldProject}, "index.html styles.css"},
		{Options{Scaffold: ScaffoldProject, Assets: AssetsFiles}, "assets/photo.png index.html styles.css"},
		{Options{Mode: ModeTailwind}, "index.html"},
		{Options{Mode: ModeTailwind, Scaffold: ScaffoldProject, Assets: AssetsFiles}, "assets/photo.png index.html input.css package.json styles.css"},
	} {
		out, err := Build(src, c.opts)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(fileNames(out), " "); got != c.want {
			t.Errorf("%+v wrote %q, want %q", c.opts, got, c.want)
		}
		html := string(out.Files[indexFile])
		if c.opts.Assets == AssetsFiles {
			if string(out.Files["assets/photo.png"]) != string(source) {
				t.Errorf("%+v: copied image differs", c.opts)
			}
			if !strings.Contains(html, `src="assets/photo.png"`) || strings.Contains(html, "data:image") {
				t.Errorf("%+v: image not referenced relatively", c.opts)
			}
		} else if !strings.Contains(html, "data:image/png;base64,") {
			t.Errorf("%+v: image not embedded", c.opts)
		}
		if c.opts.Scaffold == ScaffoldProject {
			if !strings.Contains(html, `href="styles.css"`) || strings.Contains(html, "<style") || strings.Contains(html, tailwindCDN) {
				t.Errorf("%+v: project page should link styles.css only", c.opts)
			}
		}
		if c.opts.Mode != ModeTailwind && strings.Contains(html, tailwindCDN) {
			t.Errorf("%+v: plain page loads Tailwind", c.opts)
		}
	}

	out, _ := Build(src, Options{Mode: ModeTailwind, Scaffold: ScaffoldProject})
	if css := string(out.Files[styleFile]); !strings.Contains(css, `.w-\[200px\]{width:200px}`) || !strings.Contains(css, ".bg-brand{background-color:var(--color-brand)}") {
		t.Errorf("styles.css lacks the utility rules:\n%s", css)
	}
	if in := string(out.Files[tailwindInput]); !strings.HasPrefix(in, `@import "tailwindcss"`) || !strings.Contains(in, "@theme static") {
		t.Errorf("input.css: %s", in)
	}
}

func TestHTMLSameNamedImagesKeepApart(t *testing.T) {
	a := newExportAssets(nil, false)
	dir := t.TempDir()
	for _, sub := range []string{"a", "b"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, sub, "x.png"), []byte(sub), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	first, _, _, _ := a.add(filepath.Join(dir, "a", "x.png"))
	second, _, _, _ := a.add(filepath.Join(dir, "b", "x.png"))
	again, _, _, _ := a.add(filepath.Join(dir, "a", "x.png"))
	if first != "assets/x.png" || second != "assets/x-2.png" || again != first {
		t.Fatalf("names: %s %s %s", first, second, again)
	}
}

func TestHTMLMissingImageWarnsAndStillExports(t *testing.T) {
	src, dir := htmlSource(t)
	if err := os.Remove(filepath.Join(dir, "photo.png")); err != nil {
		t.Fatal(err)
	}
	out, err := Build(src, Options{})
	if err != nil || len(out.Warnings) != 1 || !strings.Contains(out.Warnings[0], "photo.png") {
		t.Fatalf("warnings %v err %v", out.Warnings, err)
	}
}

func TestHTMLBlendModesBecomeMixBlendLayers(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[{"type":"frame","id":"board","layout":"none","x":0,"y":0,"width":100,"height":100,"fill":"#FFFFFF","children":[
 {"type":"rectangle","id":"blended","x":0,"y":0,"width":50,"height":50,"fill":["#FF0000",{"type":"color","color":"#00FF00","blendMode":"overlay"},{"type":"color","color":"#0000FF","blendMode":"linearBurn"}]},
 {"type":"rectangle","id":"plain","x":50,"y":0,"width":50,"height":50,"fill":[{"type":"color","color":"#FF0000","blendMode":"normal"}]}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	board := modelOf(sourceOf(doc)).Children[0]
	blended, plain := board.Children[0], board.Children[1]
	if len(blended.Children) != 3 {
		t.Fatalf("blended fills should stack as layers: %+v", blended.Children)
	}
	if got := declsOf(blended.Children[0])["mix-blend-mode"]; got != "" {
		t.Errorf("a normal paint got mix-blend-mode %q", got)
	}
	wantDecls(t, "overlay layer", blended.Children[1], map[string]string{"mix-blend-mode": "overlay"})
	if got := declsOf(blended.Children[2])["mix-blend-mode"]; got != "" {
		t.Errorf("linear burn has no CSS mode but got %q", got)
	}
	if len(plain.Children) != 0 || declsOf(plain)["background-color"] != "#FF0000" {
		t.Errorf("an explicit normal mode should stay a plain background: %+v", plain)
	}
}
