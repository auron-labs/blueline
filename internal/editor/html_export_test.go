package editor

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"penpoc/internal/pen"
)

const htmlFixture = `{"version":"2.22","themes":{"mode":["Light","Dark"]},
"variables":{
 "color.brand":{"type":"color","value":[{"value":"#3366FF","theme":{"mode":"Light"}},{"value":"#99BBFF","theme":{"mode":"Dark"}}]},
 "color.accent":{"type":"color","value":"$color.brand"},
 "space.md":{"type":"number","value":16},
 "radius.md":{"type":"number","value":8}},
"children":[{"type":"frame","id":"board","layout":"none","x":100,"y":50,"width":400,"height":300,"fill":"#F4F5F8","children":[
 {"type":"frame","id":"list","x":10,"y":10,"width":200,"height":120,"layout":"vertical","gap":8,"padding":"$space.md",
  "justifyContent":"center","alignItems":"end","cornerRadius":"$radius.md","fill":"$color.brand",
  "stroke":"#202430","strokeWidth":2,"opacity":0.5,
  "effect":{"type":"shadow","shadowType":"outer","offset":{"x":0,"y":4},"blur":8,"spread":1,"color":"#00000040"},
  "children":[
   {"type":"text","id":"title","content":"Hello <b>","width":"fill_container","fontSize":20,"fontWeight":"700","fontFamily":"Inter","letterSpacing":0.5,"lineHeight":1.4,"textAlign":"center","fill":"$color.accent"},
   {"type":"rectangle","id":"chip","width":50,"height":20,"fill":"#FF0000"},
   {"type":"icon","id":"heart","icon":"heart","width":24,"height":24,"fill":"#202430"},
   {"type":"frame","id":"free","layoutPosition":"absolute","x":120,"y":60,"width":30,"height":30,"fill":"#00FF00"}]},
 {"type":"rectangle","id":"grad","x":230,"y":10,"width":100,"height":100,"fill":{"type":"gradient","gradientType":"linear","rotation":90,"colors":[{"color":"#FF0000","position":0},{"color":"$color.brand","position":1}]}},
 {"type":"rectangle","id":"photo","x":230,"y":130,"width":100,"height":60,"fill":[{"type":"image","url":"photo.png","mode":"cover"},"#00000080"]},
 {"type":"frame","id":"dark","x":10,"y":200,"width":100,"height":50,"theme":{"mode":"Dark"},"fill":"$color.brand"}]}]}`

func htmlSession(t *testing.T) (*session, string) {
	t.Helper()
	dir := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 8, 4))
	img.Set(1, 1, color.RGBA{R: 255, A: 255})
	f, err := os.Create(filepath.Join(dir, "photo.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	f.Close()
	pen.TextMeasure = pen.EstimateMeasurer{}
	doc, err := pen.Parse(strings.NewReader(htmlFixture), dir)
	if err != nil {
		t.Fatal(err)
	}
	s := newSession(doc)
	s.refresh()
	return s, dir
}

// modelOf builds the style model for the whole design.
func modelOf(t *testing.T, s *session, opts htmlOptions) *htmlElem {
	t.Helper()
	box, _ := s.exportBox()
	b := &htmlBuilder{s: s, tokens: newHTMLTokens(s.doc), assets: newHTMLAssets(opts.Assets != assetsFiles)}
	return b.build(box, s.selectionRoots())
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
	s, _ := htmlSession(t)
	page := modelOf(t, s, defaultHTMLOptions())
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
	s, _ := htmlSession(t)
	out, err := s.buildHTML(htmlOptions{Mode: htmlTailwind})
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
	s, _ := htmlSession(t)
	out, _ := s.buildHTML(defaultHTMLOptions())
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

func between(s, open, close string) string {
	i := strings.Index(s, open)
	if i < 0 {
		return ""
	}
	rest := s[i+len(open):]
	return rest[:strings.Index(rest, close)]
}

func fileNames(out *htmlExport) []string {
	var names []string
	for name := range out.Files {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func TestHTMLScaffoldsAndAssets(t *testing.T) {
	s, dir := htmlSession(t)
	source, _ := os.ReadFile(filepath.Join(dir, "photo.png"))
	for _, c := range []struct {
		opts htmlOptions
		want string
	}{
		{htmlOptions{}, "index.html"},
		{htmlOptions{Assets: assetsFiles}, "assets/photo.png index.html"},
		{htmlOptions{Scaffold: scaffoldProject}, "index.html styles.css"},
		{htmlOptions{Scaffold: scaffoldProject, Assets: assetsFiles}, "assets/photo.png index.html styles.css"},
		{htmlOptions{Mode: htmlTailwind}, "index.html"},
		{htmlOptions{Mode: htmlTailwind, Scaffold: scaffoldProject, Assets: assetsFiles}, "assets/photo.png index.html input.css package.json styles.css"},
	} {
		out, err := s.buildHTML(c.opts)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(fileNames(out), " "); got != c.want {
			t.Errorf("%+v wrote %q, want %q", c.opts, got, c.want)
		}
		html := string(out.Files[indexFile])
		if c.opts.Assets == assetsFiles {
			if string(out.Files["assets/photo.png"]) != string(source) {
				t.Errorf("%+v: copied image differs", c.opts)
			}
			if !strings.Contains(html, `src="assets/photo.png"`) || strings.Contains(html, "data:image") {
				t.Errorf("%+v: image not referenced relatively", c.opts)
			}
		} else if !strings.Contains(html, "data:image/png;base64,") {
			t.Errorf("%+v: image not embedded", c.opts)
		}
		if c.opts.Scaffold == scaffoldProject {
			if !strings.Contains(html, `href="styles.css"`) || strings.Contains(html, "<style") || strings.Contains(html, tailwindCDN) {
				t.Errorf("%+v: project page should link styles.css only", c.opts)
			}
		}
		if c.opts.Mode != htmlTailwind && strings.Contains(html, tailwindCDN) {
			t.Errorf("%+v: plain page loads Tailwind", c.opts)
		}
	}

	out, _ := s.buildHTML(htmlOptions{Mode: htmlTailwind, Scaffold: scaffoldProject})
	if css := string(out.Files[styleFile]); !strings.Contains(css, `.w-\[200px\]{width:200px}`) || !strings.Contains(css, ".bg-brand{background-color:var(--color-brand)}") {
		t.Errorf("styles.css lacks the utility rules:\n%s", css)
	}
	if in := string(out.Files[tailwindInput]); !strings.HasPrefix(in, `@import "tailwindcss"`) || !strings.Contains(in, "@theme static") {
		t.Errorf("input.css: %s", in)
	}
}

func TestHTMLSameNamedImagesKeepApart(t *testing.T) {
	a := newHTMLAssets(false)
	dir := t.TempDir()
	for _, sub := range []string{"a", "b"} {
		os.MkdirAll(filepath.Join(dir, sub), 0o755)
		os.WriteFile(filepath.Join(dir, sub, "x.png"), []byte(sub), 0o644)
	}
	first, _, _, _ := a.add(filepath.Join(dir, "a", "x.png"))
	second, _, _, _ := a.add(filepath.Join(dir, "b", "x.png"))
	again, _, _, _ := a.add(filepath.Join(dir, "a", "x.png"))
	if first != "assets/x.png" || second != "assets/x-2.png" || again != first {
		t.Fatalf("names: %s %s %s", first, second, again)
	}
}

func TestExportHTMLWritesFiles(t *testing.T) {
	s, _ := htmlSession(t)
	out := filepath.Join(t.TempDir(), "site")
	warnings, err := s.ExportHTMLAs(out, htmlOptions{Mode: htmlTailwind, Scaffold: scaffoldProject, Assets: assetsFiles})
	if err != nil || len(warnings) != 0 {
		t.Fatalf("export: %v %v", warnings, err)
	}
	for _, name := range []string{"index.html", "styles.css", "input.css", "package.json", "assets/photo.png"} {
		if _, err := os.Stat(filepath.Join(out, name)); err != nil {
			t.Errorf("missing %s: %v", name, err)
		}
	}
	single := filepath.Join(t.TempDir(), "page.html")
	if _, err := s.ExportHTMLAs(single, htmlOptions{Assets: assetsFiles}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(single), "assets", "photo.png")); err != nil {
		t.Errorf("single file lacks assets beside it: %v", err)
	}
}

func TestHTMLMissingImageWarnsAndStillExports(t *testing.T) {
	s, dir := htmlSession(t)
	os.Remove(filepath.Join(dir, "photo.png"))
	out, err := s.buildHTML(defaultHTMLOptions())
	if err != nil || len(out.Warnings) != 1 || !strings.Contains(out.Warnings[0], "photo.png") {
		t.Fatalf("warnings %v err %v", out.Warnings, err)
	}
}

func TestCLIExportHTMLOptions(t *testing.T) {
	_, dir := htmlSession(t)
	file := filepath.Join(dir, "d.pen")
	os.WriteFile(file, []byte(htmlFixture), 0o644)
	site := filepath.Join(dir, "site")
	for _, args := range [][]string{
		{"export", file, "-f", "html", "-o", site, "--html-mode", "tailwind", "--scaffold", "project", "--assets", "files"},
		{"export", file, "-f", "html", "-o", filepath.Join(dir, "p.html")},
	} {
		if handled, code := RunCLI(args); !handled || code != 0 {
			t.Fatalf("%v exited %d", args, code)
		}
	}
	if _, err := os.Stat(filepath.Join(site, "input.css")); err != nil {
		t.Error(err)
	}
	for _, args := range [][]string{
		{"export", file, "-f", "html", "--html-mode", "css"},
		{"export", file, "-f", "html", "--assets", "inline"},
		{"export", file, "-f", "html", "--scaffold", "folder"},
		{"export", file, "-f", "png", "--scaffold", "project"},
	} {
		if _, code := RunCLI(args); code == 0 {
			t.Errorf("%v exited 0", args)
		}
	}
}

func TestHTMLBlendModesBecomeMixBlendLayers(t *testing.T) {
	pen.TextMeasure = pen.EstimateMeasurer{}
	doc, err := pen.Parse(strings.NewReader(`{"version":"2.22","children":[{"type":"frame","id":"board","layout":"none","x":0,"y":0,"width":100,"height":100,"fill":"#FFFFFF","children":[
 {"type":"rectangle","id":"blended","x":0,"y":0,"width":50,"height":50,"fill":["#FF0000",{"type":"color","color":"#00FF00","blendMode":"overlay"},{"type":"color","color":"#0000FF","blendMode":"linearBurn"}]},
 {"type":"rectangle","id":"plain","x":50,"y":0,"width":50,"height":50,"fill":[{"type":"color","color":"#FF0000","blendMode":"normal"}]}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newSession(doc)
	s.refresh()
	board := modelOf(t, s, defaultHTMLOptions()).Children[0]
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
