package editor

// library_starter_e2e_test.go plays the whole component-library story with the
// bundled starter kit, headless: install it from the dashboard, add it to a
// project, bind it to a design system, build a login mockup with tool calls,
// edit the design system, then update the global library and apply it.
//
// Set BLUELINE_E2E_SHOTS=<dir> to keep a screenshot of each step.

import (
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"blueline/internal/libraries"
	"blueline/internal/libraries/seed"
	"blueline/internal/projects"
	"blueline/internal/session"
	"blueline/internal/toolhost"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type e2e struct {
	t    *testing.T
	h    *toolhost.Host
	root string
}

func (e *e2e) call(name string, args map[string]any) map[string]any {
	e.t.Helper()
	payload, _ := json.Marshal(args)
	out, err := e.h.Call(name, payload)
	if err != nil {
		e.t.Fatalf("%s %s: %v", name, payload, err)
	}
	raw, _ := json.Marshal(out)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	return m
}

// shot renders d (in mode, when set) to a PNG, keeps it when asked and returns the image.
func shot(t *testing.T, d *ble.Document, mode, name string) image.Image {
	t.Helper()
	if mode != "" {
		d.ThemeOverride = ble.Theme{"mode": mode}
		defer func() { d.ThemeOverride = nil }()
	}
	out := filepath.Join(t.TempDir(), name)
	if err := session.New(d).ExportImage(out, 2); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if dir := os.Getenv("BLUELINE_E2E_SHOTS"); dir != "" {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil { //nolint:gosec // G703: artifact file under t.TempDir()
			t.Fatal(err)
		}
	}
	img, err := png.Decode(strings.NewReader(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func countColor(img image.Image, hex string) int {
	var want color.RGBA
	want.A = 255
	for i, p := range []*uint8{&want.R, &want.G, &want.B} {
		var v uint8
		for _, c := range hex[1+2*i : 3+2*i] {
			v = v<<4 | uint8(strings.IndexRune("0123456789ABCDEF", c)) //nolint:gosec // G115: hex digits index 0..15
		}
		*p = v
	}
	n := 0
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if color.RGBAModel.Convert(img.At(x, y)).(color.RGBA) == want {
				n++
			}
		}
	}
	return n
}

const loginMockup = `
const alias = "%ALIAS%", ds = "%DS%";
const page = doc.create("frame", {name: "Login", x: 0, y: 0, width: 480, layout: "vertical", alignItems: "center", gap: 16, padding: [48, 24], fill: "$" + ds + ":surface"});
const beta = doc.create("ref", {ref: alias + ":badge-default"}, page);
doc.set(beta, "descendants", {"badge-default-label": {content: "Early access"}});
const card = doc.create("ref", {ref: alias + ":card", id: "login-card", width: 380}, page);
doc.set(card, "descendants", {
  "card-title": {content: "Sign in to Acme"},
  "card-description": {content: "Enter your email and password to continue."},
  "card-content": {children: [
    {type: "ref", ref: alias + ":input", id: "email", width: "fill_container", descendants: {"input-text": {content: "you@acme.com"}}},
    {type: "ref", ref: alias + ":input", id: "password", width: "fill_container", descendants: {"input-text": {content: "Password"}}},
    {type: "frame", id: "remember", layout: "horizontal", alignItems: "center", gap: 8, children: [
      {type: "ref", ref: alias + ":checkbox-checked", id: "remember-box"},
      {type: "text", id: "remember-text", content: "Remember me", fontFamily: "$" + alias + ":font-sans", fontSize: 14, fontWeight: "500", fill: "$" + ds + ":text"}
    ]}
  ]},
  "card-footer": {children: [
    {type: "ref", ref: alias + ":button-default-md", id: "signin", width: "fill_container", descendants: {"button-default-md-label": {content: "Sign in"}}}
  ]}
});
`

func TestStarterLibraryEndToEnd(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := docpath.Canonical(t.TempDir())
	registered, _, err := projects.Register(nil, "Acme", root)
	if err != nil {
		t.Fatal(err)
	}
	project := registered[0]
	store := libraries.Store{Root: filepath.Join(t.TempDir(), "libraries")}

	// 1. Install the starter library from the dashboard.
	before := appPrefs
	t.Cleanup(func() { appPrefs = before })
	appPrefs.Appearance = "light"
	d := &dashboard{}
	d.libs = librarySection{store: store, storeReady: true}
	d.libs.refresh(true)
	tt := librariesTester(d, 1200, 800)
	dashboardShot := func(name string) {
		if dir := os.Getenv("BLUELINE_E2E_SHOTS"); dir != "" {
			f, _ := os.Create(filepath.Join(dir, name)) //nolint:gosec // G703: artifact file under t.TempDir()
			_ = png.Encode(f, tt.Image())
			_ = f.Close()
		}
	}
	dashboardShot("e2e-1a-dashboard-offer.png")
	if err := tt.Click("Add " + seed.Shadcn.Name); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if !store.StarterInstalled(seed.Shadcn) || tt.HasText("Add "+seed.Shadcn.Name) {
		t.Fatalf("starter not installed: %v", tt.Texts())
	}
	dashboardShot("e2e-1b-dashboard-installed.png")
	starterDir := filepath.Join(store.Root, seed.Shadcn.ID)

	// The catalogue of every component, light and dark, with the library's own defaults.
	_, starter, err := store.Read(seed.Shadcn.ID)
	if err != nil {
		t.Fatal(err)
	}
	columns := [3][]string{}
	for _, c := range starter.Components() {
		ref := `{"id":"i-` + c.ID + `","type":"ref","ref":"kit:` + c.ID + `"}`
		switch prefix, _, _ := strings.Cut(c.ID, "-"); prefix {
		case "button":
			columns[0] = append(columns[0], ref)
		case "input", "card", "badge":
			columns[1] = append(columns[1], ref)
		default:
			columns[2] = append(columns[2], ref)
		}
	}
	sheet, err := ble.Parse(strings.NewReader(`{"version":"1","themes":{"mode":["Light","Dark"]},"imports":{"kit":"`+seed.Shadcn.FileName+`"},"children":[
		{"id":"page","type":"frame","layout":"horizontal","gap":40,"padding":40,"alignItems":"start","fill":"$kit:background","children":[
		 {"id":"col1","type":"frame","layout":"vertical","gap":12,"children":[`+strings.Join(columns[0], ",")+`]},
		 {"id":"col2","type":"frame","layout":"vertical","gap":16,"children":[`+strings.Join(columns[1], ",")+`]},
		 {"id":"col3","type":"frame","layout":"vertical","gap":16,"children":[`+strings.Join(columns[2], ",")+`]}]}]}`), starterDir)
	if err != nil {
		t.Fatal(err)
	}
	if countColor(shot(t, sheet, "Light", "e2e-starter-light.png"), "#171717") == 0 || countColor(shot(t, sheet, "Dark", "e2e-starter-dark.png"), "#0A0A0A") == 0 {
		t.Fatal("catalogue lacks the starter's light or dark colours")
	}

	// 2. Add it to the project and create the Acme design system.
	h := toolhost.NewHeadlessHost(&project, toolhost.RefuseToAsk)
	h.UseLibraryStore(store)
	e := &e2e{t: t, h: h, root: root}
	e.call("add_library_to_project", map[string]any{"libraryId": seed.Shadcn.ID})
	acme := e.call("create_design_system", map[string]any{"title": "Acme"})["filePath"].(string)
	op := func(kind string, args map[string]any) map[string]any { args["op"] = kind; return args }
	e.call("update_design_system", map[string]any{"filePath": acme, "operations": []any{
		op("addMode", map[string]any{"name": "Light"}),
		op("addMode", map[string]any{"name": "Dark"}),
		op("addToken", map[string]any{"name": "brand", "type": "color", "values": map[string]any{"Light": "#E11D48", "Dark": "#FB7185"}}),
		op("addToken", map[string]any{"name": "surface", "type": "color", "values": map[string]any{"Light": "#FFFBF5", "Dark": "#1C1917"}}),
		op("addToken", map[string]any{"name": "text", "type": "color", "values": map[string]any{"Light": "#1C1917", "Dark": "#FAFAF9"}}),
		op("addToken", map[string]any{"name": "radius", "type": "number", "value": 12}),
	}})
	e.call("save", map[string]any{"filePath": acme})

	// 3. Bind the contract (auto-match proposes, the agent applies) and build the mockup.
	mockup := e.call("create_design", map[string]any{"name": "Login", "designSystem": "Acme"})["filePath"].(string)
	used := e.call("use_library", map[string]any{"filePath": mockup, "library": "starter-ui"})
	alias := used["alias"].(string)
	proposed := e.call("bind_library_tokens", map[string]any{"library": "starter-ui", "autoMatch": true})
	suggested, _ := proposed["suggestedBindings"].(map[string]any)
	for contract, token := range map[string]string{"primary": "brand", "background": "surface", "foreground": "text", "radius": "radius", "card": "surface"} {
		if suggested[contract] != token {
			t.Fatalf("auto-match %s = %v, want %s (all: %v)", contract, suggested[contract], token, suggested)
		}
	}
	e.call("bind_library_tokens", map[string]any{"library": "starter-ui", "bindings": suggested})
	ds := ""
	for name, path := range h.Session(mockup).Doc.Imports {
		if strings.HasSuffix(path, "Acme.lib.ble") {
			ds = name
		}
	}
	if ds == "" {
		t.Fatalf("the mockup does not import Acme: %v", h.Session(mockup).Doc.Imports)
	}
	script := strings.NewReplacer("%ALIAS%", alias, "%DS%", ds).Replace(loginMockup)
	e.call("execute", map[string]any{"filePath": mockup, "input": script})
	e.call("save", map[string]any{"filePath": mockup})
	doc := h.Session(mockup).Doc

	light := shot(t, doc, "Light", "e2e-3-login-light.png")
	dark := shot(t, doc, "Dark", "e2e-3-login-dark.png")
	if countColor(light, "#E11D48") < 1000 || countColor(dark, "#FB7185") < 1000 {
		t.Fatalf("components do not wear Acme's brand: light %d, dark %d", countColor(light, "#E11D48"), countColor(dark, "#FB7185"))
	}
	if countColor(light, "#171717") != 0 {
		t.Fatal("the starter's default primary still shows after binding")
	}
	if countColor(light, "#FFFBF5") == 0 {
		t.Fatal("the page and cards do not take Acme's surface")
	}

	// 4. Edit the design system: the open mockup recolours at once.
	e.call("update_design_system", map[string]any{"filePath": acme, "operations": []any{
		op("setToken", map[string]any{"name": "brand", "values": map[string]any{"Light": "#2563EB", "Dark": "#60A5FA"}}),
	}})
	e.call("save", map[string]any{"filePath": acme})
	recolored := shot(t, doc, "Light", "e2e-4-login-recolored.png")
	if countColor(recolored, "#2563EB") < 1000 || countColor(recolored, "#E11D48") != 0 {
		t.Fatalf("editing Acme's brand did not recolour the components: new %d, old %d", countColor(recolored, "#2563EB"), countColor(recolored, "#E11D48"))
	}

	// 5. Change the global library (a taller default Button), then update the project.
	_, global, err := store.Read(seed.Shadcn.ID)
	if err != nil {
		t.Fatal(err)
	}
	global.Find("button-default-md").Set("height", 44)
	if err := libraries.Save(filepath.Join(starterDir, seed.Shadcn.FileName), global); err != nil {
		t.Fatal(err)
	}
	listed := e.call("list_libraries", nil)
	status := listed["project"].(map[string]any)["libraries"].([]any)[0].(map[string]any)["status"].(map[string]any)
	if status["updateAvailable"] != true || status["globalRevision"] != float64(2) {
		t.Fatalf("status after bumping the global copy: %v", status)
	}
	preview := e.call("get_library_update", map[string]any{"library": "starter-ui"})
	if breaking, _ := preview["breakingUsages"].([]any); len(breaking) != 0 {
		t.Fatalf("a taller Button must not break the mockup: %v", breaking)
	}
	applied := e.call("apply_library_update", map[string]any{"library": "starter-ui"})
	if applied["ok"] != true {
		t.Fatalf("apply: %v", applied)
	}
	doc = h.Session(mockup).Doc
	updated := shot(t, doc, "Light", "e2e-5-login-updated.png")
	if countColor(updated, "#2563EB") < 1000 || countColor(updated, "#171717") != 0 {
		t.Fatalf("the update lost the binding: brand %d, default primary %d", countColor(updated, "#2563EB"), countColor(updated, "#171717"))
	}
	if updated.Bounds().Dy() <= recolored.Bounds().Dy() {
		t.Fatalf("the taller Button did not arrive: page height %d, was %d", updated.Bounds().Dy(), recolored.Bounds().Dy())
	}
	e.call("save", map[string]any{"filePath": mockup})
	saved := readMockup(t, mockup)
	savedDark := shot(t, saved, "Dark", "e2e-5-login-updated-dark.png")
	if countColor(savedDark, "#60A5FA") < 1000 {
		t.Fatalf("the saved mockup does not render Acme's dark brand: %d", countColor(savedDark, "#60A5FA"))
	}
}
