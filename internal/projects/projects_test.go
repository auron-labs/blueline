package projects

import (
	"os"
	"path/filepath"
	"penpoc/internal/pen"
	"strings"
	"testing"
	"time"
)

func TestProjectRegistryDiscovery(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	if _, err := os.Stat(filepath.Join(root, ".pen")); !os.IsNotExist(err) {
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
	dir := filepath.Join(root, ".pen")
	if err := os.WriteFile(filepath.Join(dir, "valid.pen"), []byte(`{"version":"2.22","children":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bad.pen"), []byte(`invalid`), 0o600); err != nil {
		t.Fatal(err)
	}
	designs, err := DiscoverDesigns(ps[0])
	if err != nil || len(designs) != 2 || designs[0].Err == nil || designs[1].Err != nil {
		t.Fatalf("discovery: %#v %v", designs, err)
	}
	if err := os.Remove(filepath.Join(dir, "bad.pen")); err != nil {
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
	ps, err = Relink(ps, 0, moved)
	if err != nil {
		t.Fatal(err)
	}
	if err := Save(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(moved, ".pen", "valid.pen")); err != nil {
		t.Fatal("removal touched files", err)
	}
	if _, _, err := Register(nil, "x", ""); err == nil {
		t.Fatal("empty location accepted")
	}
}

func TestProjectWatchRefreshesExternalChanges(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".pen"), 0o700); err != nil {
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
	if err := os.WriteFile(filepath.Join(root, ".pen", "new.pen"), []byte(`{"version":"2.22","children":[]}`), 0o600); err != nil {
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
	dir := filepath.Join(root, ".pen")
	fixture, err := os.ReadFile(filepath.Join("../../fixtures", "nested-frame.pen"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "valid.pen"), fixture, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "unsupported.pen"), []byte(`{"version":"0.1","children":[]}`), 0o600); err != nil {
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
	if err := os.WriteFile(filepath.Join(conflict, ".pen"), []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Register(ps, "conflict", conflict); err == nil {
		t.Fatal("accepted a file as the design directory")
	}
	if data, err := os.ReadFile(filepath.Join(conflict, ".pen")); err != nil || string(data) != "existing" {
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
	if first == second || filepath.Base(second) != "Untitled 2.pen" {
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
	lib := `{"version":"2.22","children":[{"id":"component","type":"frame","reusable":true,"width":100,"height":100,"fill":{"type":"image","url":"assets/image.png"}}]}`
	if err := os.WriteFile(filepath.Join(source, "library.pen"), []byte(lib), 0o600); err != nil {
		t.Fatal(err)
	}
	raw := `{"version":"2.22","imports":{"ui":"library.pen"},"children":[{"id":"screen","type":"frame","width":100,"height":100,"fill":{"type":"image","url":"assets/image.png"},"children":[{"id":"ref","type":"ref","ref":"ui:component"}]}]}`
	sourcePath := filepath.Join(source, "Untitled.pen")
	if err := os.WriteFile(sourcePath, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	imported, err := ImportDesign(ps[0], sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(imported) != "Untitled 3.pen" {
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
	doc, err := pen.Parse(f, filepath.Dir(imported))
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.LibErrors()) != 0 {
		t.Fatalf("library copy: %v", doc.LibErrors())
	}
	fill := doc.Children[0].Props["fill"].(map[string]any)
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
		fill := lib.Children[0].Props["fill"].(map[string]any)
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
	source := filepath.Join(t.TempDir(), "gone.pen")
	if err := os.WriteFile(source, []byte(`{"version":"2.22","children":[{"id":"image","type":"rectangle","fill":{"type":"image","url":"missing.png"}}]}`), 0o600); err != nil {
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
	defer f.Close()
	doc, err := pen.Parse(f, filepath.Dir(imported))
	if err != nil {
		t.Fatal(err)
	}
	if url := doc.Children[0].Props["fill"].(map[string]any)["url"]; url != "missing.png" {
		t.Fatalf("reference rewritten to %v", url)
	}
}

func TestProjectImportFailureCleansStaging(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ps, _, err := Register(nil, "Example", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "bad.pen")
	if err := os.WriteFile(source, []byte(`{"version":"2.22","imports":{"kit":"missing.lib.pen"},"children":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportDesign(ps[0], source); err == nil {
		t.Fatal("missing library accepted")
	}
	entries, err := os.ReadDir(filepath.Join(ps[0].Path, ".pen"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("partial import left behind: %v %v", entries, err)
	}
	if err := os.WriteFile(source, []byte(`{"version":"2.22","imports":{"self":"bad.pen"},"children":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportDesign(ps[0], source); err == nil || !strings.Contains(err.Error(), "cyclic") {
		t.Fatalf("cyclic import: %v", err)
	}
}

func TestRenamedDesignKeepsLastDesignAndSystemLink(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	ps, _, err := Register(nil, "Example", root)
	if err != nil {
		t.Fatal(err)
	}
	system, err := CreateProjectDesignSystem(ps[0], "Brand")
	if err != nil {
		t.Fatal(err)
	}
	first, err := CreateNamedDesignUsingSystem(ps[0], "Untitled", system, pen.Theme{})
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

	renamed := filepath.Join(filepath.Dir(first), "Renamed.pen")
	if err := os.Rename(first, renamed); err != nil {
		t.Fatal(err)
	}
	if err := RenameRememberedDesign(first, renamed); err != nil {
		t.Fatal(err)
	}
	if loaded, _ := Load(); loaded[0].LastDesign != "Renamed.pen" {
		t.Fatalf("last design %q after renaming it", loaded[0].LastDesign)
	}

	// Renaming some other design leaves the last design alone.
	other := filepath.Join(filepath.Dir(second), "Other.pen")
	if err := os.Rename(second, other); err != nil {
		t.Fatal(err)
	}
	if err := RenameRememberedDesign(second, other); err != nil {
		t.Fatal(err)
	}
	if loaded, _ := Load(); loaded[0].LastDesign != "Renamed.pen" {
		t.Fatalf("last design %q after renaming another", loaded[0].LastDesign)
	}
}

func TestDiscoverDesignsReflectsEditedAndRemovedFiles(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".pen")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "a.pen")
	write := func(doc string, mod time.Time) {
		t.Helper()
		if err := os.WriteFile(file, []byte(doc), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(file, mod, mod); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"version":"2.22","children":[]}`, time.Unix(1000, 0))
	p := Project{Path: root}
	designs, err := DiscoverDesigns(p)
	if err != nil || len(designs) != 1 || designs[0].Screens != 0 {
		t.Fatalf("initial: %+v %v", designs, err)
	}
	write(`{"version":"2.22","children":[{"type":"frame","id":"f1"}]}`, time.Unix(2000, 0))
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
	if err := os.Mkdir(filepath.Join(root, ".pen"), 0o700); err != nil {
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
