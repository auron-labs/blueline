package projects

import (
	"blueline/internal/ble"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProjectRegistryDiscovery(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	if _, err := os.Stat(filepath.Join(root, ".blueline")); !os.IsNotExist(err) {
		t.Fatal("preview mutated folder")
	}
	ps, i, err := Register(nil, "Example", root)
	if err != nil || i != 0 {
		t.Fatalf("register: %v %d", err, i)
	}
	link := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	ps, i, err = Register(ps, "Other", link)
	if err != nil || i != 0 || len(ps) != 1 {
		t.Fatalf("duplicate: %v %d %v", err, i, ps)
	}
	loaded, err := Load()
	if err != nil || len(loaded) != 1 || loaded[0].Name != "Example" {
		t.Fatalf("load: %v %v", loaded, err)
	}
	dir := filepath.Join(root, ".blueline")
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("registering made the design folder")
	}
	if err := Initialize(ps[0]); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "valid.ble"), []byte(`{"version":"1","children":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bad.ble"), []byte(`invalid`), 0o600); err != nil {
		t.Fatal(err)
	}
	designs, err := DiscoverDesigns(ps[0])
	if err != nil || len(designs) != 2 || designs[0].Err == nil || designs[1].Err != nil {
		t.Fatalf("discovery: %#v %v", designs, err)
	}
	if err := os.Remove(filepath.Join(dir, "bad.ble")); err != nil {
		t.Fatal(err)
	}
	designs, err = DiscoverDesigns(ps[0])
	if err != nil || len(designs) != 1 {
		t.Fatalf("refresh: %v %v", designs, err)
	}
	moved := filepath.Join(t.TempDir(), "moved")
	if err := os.Rename(root, moved); err != nil {
		t.Fatal(err)
	}
	if _, err := DiscoverDesigns(ps[0]); err == nil {
		t.Fatal("missing project not reported")
	}
	if _, err = Relink(ps, 0, moved); err != nil {
		t.Fatal(err)
	}
	if err := Save(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(moved, ".blueline", "valid.ble")); err != nil {
		t.Fatal("removal touched files", err)
	}
	if _, _, err := Register(nil, "x", ""); err == nil {
		t.Fatal("empty location accepted")
	}
}

func TestProjectWatchRefreshesExternalChanges(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".blueline"), 0o700); err != nil {
		t.Fatal(err)
	}
	selections := make(chan Project, 1)
	stop := make(chan struct{})
	defer close(stop)
	updates := make(chan []Design, 10)
	go WatchDesigns(selections, stop, 20*time.Millisecond, func(_ Project, designs []Design, err error) {
		if err == nil {
			select {
			case updates <- designs:
			default:
			}
		}
	})
	selections <- Project{Path: root}
	select {
	case designs := <-updates:
		if len(designs) != 0 {
			t.Fatalf("initial designs: %v", designs)
		}
	case <-time.After(time.Second):
		t.Fatal("no initial discovery")
	}
	if err := os.WriteFile(filepath.Join(root, ".blueline", "new.ble"), []byte(`{"version":"1","children":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	timeout := time.After(time.Second)
	for {
		select {
		case designs := <-updates:
			if len(designs) == 1 && designs[0].Err == nil {
				return
			}
		case <-timeout:
			t.Fatal("external change not discovered")
		}
	}
}

func TestProjectDiscoveryMetadataAndLocationErrors(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	ps, _, err := Register(nil, "Designs", root)
	if err != nil {
		t.Fatal(err)
	}
	if err := Initialize(ps[0]); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, ".blueline")
	fixture, err := os.ReadFile(filepath.Join("../../fixtures", "nested-frame.ble"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "valid.ble"), fixture, 0o600); err != nil { //nolint:gosec // G703: test fixture written inside t.TempDir
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "unsupported.ble"), []byte(`{"version":"0.1","children":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	designs, err := DiscoverDesigns(ps[0])
	if err != nil || len(designs) != 2 {
		t.Fatalf("discovery: %#v, %v", designs, err)
	}
	if designs[0].Err == nil || designs[1].Err != nil || designs[1].Screens == 0 || designs[1].Modified.IsZero() {
		t.Fatalf("metadata: %#v", designs)
	}
	conflict := t.TempDir()
	if err := os.WriteFile(filepath.Join(conflict, ".blueline"), []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Register(ps, "conflict", conflict); err == nil {
		t.Fatal("accepted a file as the design directory")
	}
	if data, err := os.ReadFile(filepath.Join(conflict, ".blueline")); err != nil || string(data) != "existing" {
		t.Fatalf("modified conflicting file: %q, %v", data, err)
	}
}

func TestProjectNewAndImportPreserveFilesAndDependencies(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ps, _, err := Register(nil, "Example", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	first, err := CreateDesign(ps[0])
	if err != nil {
		t.Fatal(err)
	}
	second, err := CreateDesign(ps[0])
	if err != nil {
		t.Fatal(err)
	}
	if first == second || filepath.Base(second) != "Untitled 2.ble" {
		t.Fatalf("collision: %s %s", first, second)
	}
	original, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	source := t.TempDir()
	if err := os.Mkdir(filepath.Join(source, "assets"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "assets", "image.png"), []byte("image fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	lib := `{"version":"1","children":[{"id":"component","type":"frame","reusable":true,"width":100,"height":100,"fill":{"type":"image","url":"assets/image.png"}}]}`
	if err := os.WriteFile(filepath.Join(source, "library.ble"), []byte(lib), 0o600); err != nil {
		t.Fatal(err)
	}
	raw := `{"version":"1","imports":{"ui":"library.ble"},"children":[{"id":"screen","type":"frame","width":100,"height":100,"fill":{"type":"image","url":"assets/image.png"},"children":[{"id":"ref","type":"ref","ref":"ui:component"}]}]}`
	sourcePath := filepath.Join(source, "Untitled.ble")
	if err := os.WriteFile(sourcePath, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	imported, err := ImportDesign(ps[0], sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(imported) != "Untitled 3.ble" {
		t.Fatal(imported)
	}
	if err := RememberDesign(imported); err != nil {
		t.Fatal(err)
	}
	saved, err := Load()
	if err != nil || saved[0].LastDesign != filepath.Base(imported) {
		t.Fatalf("resume not remembered: %v %v", saved, err)
	}
	if err := os.RemoveAll(source); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(imported)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := ble.Parse(f, filepath.Dir(imported))
	_ = f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.LibErrors()) != 0 {
		t.Fatalf("library copy: %v", doc.LibErrors())
	}
	fill := doc.Children[0].Value("fill").(map[string]any)
	asset, err := doc.ResolveURI(fill["url"].(string))
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(asset)
	if err != nil || string(data) != "image fixture" {
		t.Fatalf("asset copy: %q %v", data, err)
	}
	for alias := range doc.Imports {
		lib := doc.Library(alias)
		fill := lib.Children[0].Value("fill").(map[string]any)
		asset, err := lib.ResolveURI(fill["url"].(string))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(asset); err != nil {
			t.Fatalf("library asset: %v", err)
		}
	}
	unchanged, err := os.ReadFile(first)
	if err != nil || string(unchanged) != string(original) {
		t.Fatalf("existing file changed: %v", err)
	}
}

func TestImportDesignKeepsMissingImageReference(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ps, _, err := Register(nil, "Example", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "gone.ble")
	if err := os.WriteFile(source, []byte(`{"version":"1","children":[{"id":"image","type":"rectangle","fill":{"type":"image","url":"missing.png"}}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	imported, err := ImportDesign(ps[0], source)
	if err != nil {
		t.Fatalf("a missing image blocked the import: %v", err)
	}
	f, err := os.Open(imported)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	doc, err := ble.Parse(f, filepath.Dir(imported))
	if err != nil {
		t.Fatal(err)
	}
	if url := doc.Children[0].Value("fill").(map[string]any)["url"]; url != "missing.png" {
		t.Fatalf("reference rewritten to %v", url)
	}
}

func TestProjectImportFailureCleansStaging(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ps, _, err := Register(nil, "Example", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "bad.ble")
	if err := os.WriteFile(source, []byte(`{"version":"1","imports":{"kit":"missing.lib.ble"},"children":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportDesign(ps[0], source); err == nil {
		t.Fatal("missing library accepted")
	}
	entries, err := os.ReadDir(filepath.Join(ps[0].Path, ".blueline"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("partial import left behind: %v %v", entries, err)
	}
	if err := os.WriteFile(source, []byte(`{"version":"1","imports":{"self":"bad.ble"},"children":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportDesign(ps[0], source); err == nil || !strings.Contains(err.Error(), "cyclic") {
		t.Fatalf("cyclic import: %v", err)
	}
}

func TestImportWithoutDependenciesLeavesOnlyTheDesign(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ps, _, err := Register(nil, "Example", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "plain.ble")
	if err := os.WriteFile(source, []byte(`{"version":"1","children":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportDesign(ps[0], source); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(ps[0].Path, ".blueline"))
	if err != nil || len(entries) != 1 || entries[0].Name() != "plain.ble" {
		t.Fatalf("design folder after import: %v %v", entries, err)
	}
}

func TestRelinkRefusesAFolderRegisteredThroughASymlink(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	target := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(target, link); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	ps := []Project{{Name: "A", Path: link}, {Name: "B", Path: t.TempDir()}}
	if err := os.MkdirAll(DesignDir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Relink(ps, 1, target); err == nil {
		t.Fatal("relinked onto a folder another project already uses")
	}
}

func TestRenamedDesignKeepsLastDesignAndSystemLink(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	ps, _, err := Register(nil, "Example", root)
	if err != nil {
		t.Fatal(err)
	}
	system, err := CreateProjectDesignSystem(ps[0], "Brand", nil)
	if err != nil {
		t.Fatal(err)
	}
	first, err := CreateNamedDesignUsingSystem(ps[0], "Untitled", system, ble.Theme{})
	if err != nil {
		t.Fatal(err)
	}
	second, err := CreateNamedDesign(ps[0], "Second")
	if err != nil {
		t.Fatal(err)
	}
	if err := RememberDesign(first); err != nil {
		t.Fatal(err)
	}
	designs, err := DiscoverDesigns(ps[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range designs {
		if want := map[string]string{first: system}[d.Path]; d.Uses != want {
			t.Errorf("%s attached to %q, want %q", d.Path, d.Uses, want)
		}
	}

	renamed := filepath.Join(filepath.Dir(first), "Renamed.ble")
	if err := os.Rename(first, renamed); err != nil {
		t.Fatal(err)
	}
	if err := RenameRememberedDesign(first, renamed); err != nil {
		t.Fatal(err)
	}
	if loaded, _ := Load(); loaded[0].LastDesign != "Renamed.ble" {
		t.Fatalf("last design %q after renaming it", loaded[0].LastDesign)
	}

	// Renaming some other design leaves the last design alone.
	other := filepath.Join(filepath.Dir(second), "Other.ble")
	if err := os.Rename(second, other); err != nil {
		t.Fatal(err)
	}
	if err := RenameRememberedDesign(second, other); err != nil {
		t.Fatal(err)
	}
	if loaded, _ := Load(); loaded[0].LastDesign != "Renamed.ble" {
		t.Fatalf("last design %q after renaming another", loaded[0].LastDesign)
	}
}

func TestDiscoverDesignsReflectsEditedAndRemovedFiles(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".blueline")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "a.ble")
	write := func(doc string, mod time.Time) {
		t.Helper()
		if err := os.WriteFile(file, []byte(doc), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(file, mod, mod); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"version":"1","children":[]}`, time.Unix(1000, 0))
	p := Project{Path: root}
	designs, err := DiscoverDesigns(p)
	if err != nil || len(designs) != 1 || designs[0].Screens != 0 {
		t.Fatalf("initial: %+v %v", designs, err)
	}
	write(`{"version":"1","children":[{"type":"frame","id":"f1"}]}`, time.Unix(2000, 0))
	if designs, _ = DiscoverDesigns(p); len(designs) != 1 || designs[0].Screens != 1 {
		t.Fatalf("edited: %+v", designs)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if designs, _ = DiscoverDesigns(p); len(designs) != 0 {
		t.Fatalf("removed: %+v", designs)
	}
}

func TestWatchDesignsPublishesOnlyChanges(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".blueline"), 0o700); err != nil {
		t.Fatal(err)
	}
	selections := make(chan Project, 1)
	stop := make(chan struct{})
	published := make(chan struct{}, 100)
	go WatchDesigns(selections, stop, 10*time.Millisecond, func(Project, []Design, error) { published <- struct{}{} })
	selections <- Project{Path: root}
	time.Sleep(200 * time.Millisecond)
	close(stop)
	if n := len(published); n != 1 {
		t.Fatalf("idle watcher published %d times, want 1", n)
	}
}

func TestDesignToOpenPrefersLastThenFirstDesignThenSystemThenNew(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	ps, _, err := Register(nil, "Example", root)
	if err != nil {
		t.Fatal(err)
	}
	p := ps[0]
	if err := Initialize(p); err != nil {
		t.Fatal(err)
	}
	dir := DesignDir(root)
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	created, err := DesignToOpen(p)
	if err != nil || filepath.Base(created) != "Untitled.ble" {
		t.Fatalf("empty project opened %q, %v; want a new Untitled design", created, err)
	}
	if err := os.Remove(created); err != nil {
		t.Fatal(err)
	}

	write("Brand.lib.ble", `{"version":"1","children":[],"blueline":{"schemaVersion":1,"designSystem":{"title":"Brand"}}}`)
	if got, err := DesignToOpen(p); err != nil || filepath.Base(got) != "Brand.lib.ble" {
		t.Fatalf("project with only a design system opened %q, %v", got, err)
	}

	write("b.ble", `{"version":"1","children":[]}`)
	write("a.ble", `invalid`)
	if got, err := DesignToOpen(p); err != nil || filepath.Base(got) != "b.ble" {
		t.Fatalf("opened %q, %v; want the first readable design", got, err)
	}

	write("c.ble", `{"version":"1","children":[]}`)
	p.LastDesign = "c.ble"
	if got, err := DesignToOpen(p); err != nil || filepath.Base(got) != "c.ble" {
		t.Fatalf("opened %q, %v; want the design shown last", got, err)
	}
	p.LastDesign = "gone.ble"
	if got, err := DesignToOpen(p); err != nil || filepath.Base(got) != "b.ble" {
		t.Fatalf("opened %q, %v; a missing last design should fall back to the first", got, err)
	}
}

func TestMarkOpenedRecordsTheTime(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	if _, _, err := Register(nil, "Example", root); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 14, 9, 30, 0, 0, time.UTC)
	if err := MarkOpened(root, at); err != nil {
		t.Fatal(err)
	}
	ps, err := Load()
	if err != nil || len(ps) != 1 || !ps[0].Opened.Equal(at) {
		t.Fatalf("opened = %v, %v", ps, err)
	}
	if err := MarkOpened(t.TempDir(), at.Add(time.Hour)); err != nil {
		t.Fatalf("an unregistered folder: %v", err)
	}
}

func TestInitializeRecreatesTheDesignFolder(t *testing.T) {
	root := t.TempDir()
	if err := Initialize(Project{Path: root}); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(DesignDir(root)); err != nil || !info.IsDir() {
		t.Fatalf("design folder not created: %v", err)
	}
}

// A folder that never had a design has no .blueline folder to be found by.
func TestRelinkAProjectThatWasNeverSetUp(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ps, _, err := Register(nil, "Site", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	moved := t.TempDir()
	if _, err := Relink(ps, 0, moved); err != nil {
		t.Fatalf("relink: %v", err)
	}
	ps[0].LastDesign = "Home.ble"
	if _, err := Relink(ps, 0, moved); err == nil {
		t.Fatal("a project with a design moved to a folder without any")
	}
}
