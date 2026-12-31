package projects

import (
	"blueline/internal/ble"
	"blueline/internal/designfile"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const emptyDesign = `{"version":"1","children":[]}`

func registered(t *testing.T) Project {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ps, _, err := Register(nil, "Example", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return ps[0]
}

func writeAt(t *testing.T, p Project, rel, content string) string {
	t.Helper()
	file := filepath.Join(DesignDir(p.Path), filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestDiscoveryFindsDesignsAndFoldersAtAnyDepth(t *testing.T) {
	p := registered(t)
	for _, rel := range []string{
		"Home.ble", "mobile/Home.ble", "mobile/flows/Runs.ble",
		// None of these hold designs.
		".import-1/1-dep.ble", "mobile/.hidden.ble", "assets/a.ble", "mobile/assets/b.ble",
		"mobile/fonts/c.ble", "libraries/kit/kit.lib.ble", "scripts/d.ble", "data/e.ble", "types/f.ble",
	} {
		writeAt(t, p, rel, emptyDesign)
	}
	writeAt(t, p, "Home-export/manifest.json", "{}")
	if err := os.MkdirAll(filepath.Join(DesignDir(p.Path), "emails", "drafts"), 0o700); err != nil {
		t.Fatal(err)
	}

	designs, err := DiscoverDesigns(p)
	if err != nil {
		t.Fatal(err)
	}
	found := make([]string, 0, len(designs))
	for _, d := range designs {
		if d.RelPath() != filepath.ToSlash(strings.TrimPrefix(d.Path, DesignDir(p.Path)+string(filepath.Separator))) {
			t.Errorf("%s is in folder %q", d.Path, d.Folder)
		}
		found = append(found, d.RelPath())
	}
	if want := []string{"Home.ble", "mobile/Home.ble", "mobile/flows/Runs.ble"}; !slices.Equal(found, want) {
		t.Fatalf("designs %v, want %v", found, want)
	}
	folders, err := DiscoverFolders(p)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"emails", "emails/drafts", "mobile", "mobile/flows"}; !slices.Equal(folders, want) {
		t.Fatalf("folders %v, want %v", folders, want)
	}
}

func TestLastDesignTellsApartDesignsOfOneName(t *testing.T) {
	p := registered(t)
	writeAt(t, p, "Home.ble", emptyDesign)
	nested := writeAt(t, p, "mobile/Home.ble", emptyDesign)
	if err := RememberDesign(nested); err != nil {
		t.Fatal(err)
	}
	ps, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := DesignToOpen(ps[0]); err != nil || got != nested {
		t.Fatalf("opens %s (%v), want %s", got, err, nested)
	}
}

func TestFolderOperations(t *testing.T) {
	p := registered(t)
	folder, err := CreateFolder(p, "", " mobile ")
	if err != nil || folder != "mobile" {
		t.Fatalf("create folder: %q %v", folder, err)
	}
	if folder, err = CreateFolder(p, "mobile", "flows"); err != nil || folder != "mobile/flows" {
		t.Fatalf("create nested folder: %q %v", folder, err)
	}
	first, err := CreateDesignIn(p, folder, "Runs")
	if err != nil {
		t.Fatal(err)
	}
	second, err := CreateDesignIn(p, folder, "Runs")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(DesignDir(p.Path), "mobile", "flows", "Runs.ble"); first != want || filepath.Base(second) != "Runs 2.ble" {
		t.Fatalf("created %s and %s", first, second)
	}

	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(DesignDir(p.Path), "linked")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(outside, "inner"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", ".", "..", "../..", "/tmp", "mobile/../..", "linked", "linked/inner", "assets", "libraries", "missing"} {
		if err := DeleteFolder(p, bad); err == nil {
			t.Errorf("deleted %q", bad)
		}
		if _, _, err := RenameFolder(p, bad, "renamed"); err == nil {
			t.Errorf("renamed %q", bad)
		}
		if bad == "" {
			continue // .blueline itself takes new designs and folders
		}
		if _, err := CreateDesignIn(p, bad, "x"); err == nil {
			t.Errorf("created a design in %q", bad)
		}
		if _, err := CreateFolder(p, bad, "x"); err == nil {
			t.Errorf("created a folder in %q", bad)
		}
	}
	for _, bad := range []string{"", "..", "a/b", `a\b`, ".hidden", "assets", "Libraries"} {
		if _, err := CreateFolder(p, "", bad); err == nil {
			t.Errorf("created folder %q", bad)
		}
		if _, _, err := RenameFolder(p, "mobile", bad); err == nil {
			t.Errorf("renamed to %q", bad)
		}
	}
	if _, err := CreateFolder(p, "", "mobile"); err == nil {
		t.Fatal("created a folder that exists")
	}
	if _, err := CreateFolder(p, "", "web"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := RenameFolder(p, "mobile", "web"); err == nil {
		t.Fatal("renamed onto another folder")
	}

	if err := DeleteFolder(p, "mobile"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(DesignDir(p.Path), "mobile")); !os.IsNotExist(err) {
		t.Fatalf("folder left behind: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "inner")); err != nil {
		t.Fatal("deleted through a link", err)
	}
}

// load parses a design and fails when anything it imports is unavailable.
func load(t *testing.T, file string) *ble.Document {
	t.Helper()
	doc, err := designfile.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.LibErrors()) > 0 {
		t.Fatalf("%s: %v", file, doc.LibErrors())
	}
	return doc
}

// assertResolves checks that every image the design's layers name exists.
func assertResolves(t *testing.T, file string) {
	t.Helper()
	doc := load(t, file)
	rewriteNodeFiles(doc, func(uri string) string {
		path, err := doc.ResolveURI(uri)
		if err == nil {
			_, err = os.Stat(path)
		}
		if err != nil {
			t.Errorf("%s names %s: %v", file, uri, err)
		}
		return uri
	})
}

func imageDesign(url string) string {
	return `{"version":"1","children":[{"type":"frame","id":"f","fill":{"type":"image","url":"` + url + `"}}]}`
}

func TestImportsAndImagesFollowAcrossFolders(t *testing.T) {
	p := registered(t)
	rootSystem, err := CreateProjectDesignSystem(p, "Brand", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CreateFolder(p, "", "mobile"); err != nil {
		t.Fatal(err)
	}
	system, err := ble.NewDesignSystem("Kit").Bytes()
	if err != nil {
		t.Fatal(err)
	}
	writeAt(t, p, "mobile/Kit.lib.ble", string(system))
	writeAt(t, p, "mobile/assets/shot.png", "png")
	writeAt(t, p, "assets/root.png", "png")

	// A design in each place, using the system and an image of the other.
	attach := func(rel, system, image string) {
		t.Helper()
		file := writeAt(t, p, rel, imageDesign(image))
		doc := load(t, file)
		if err := ble.NewWorkspace(doc).AttachDesignSystem(system); err != nil {
			t.Fatal(err)
		}
		data, err := doc.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		writeAt(t, p, rel, string(data))
	}
	attach("Home.ble", filepath.Join(DesignDir(p.Path), "mobile", "Kit.lib.ble"), "mobile/assets/shot.png")
	attach("mobile/Runs.ble", rootSystem, "../assets/root.png")
	if err := RememberDesign(filepath.Join(DesignDir(p.Path), "mobile", "Runs.ble")); err != nil {
		t.Fatal(err)
	}

	folder, moves, err := RenameFolder(p, "mobile", "phone")
	if err != nil || folder != "phone" || len(moves) != 2 {
		t.Fatalf("rename: %q %v %v", folder, moves, err)
	}
	for _, rel := range []string{"Home.ble", "phone/Runs.ble"} {
		file := filepath.Join(DesignDir(p.Path), filepath.FromSlash(rel))
		assertResolves(t, file)
		if len(load(t, file).Imports) != 1 {
			t.Errorf("%s lost its design system", rel)
		}
	}
	designs, err := DiscoverDesigns(p)
	if err != nil {
		t.Fatal(err)
	}
	uses := map[string]string{}
	for _, d := range designs {
		uses[d.RelPath()] = d.Uses
	}
	if want := filepath.Join(DesignDir(p.Path), "phone", "Kit.lib.ble"); uses["Home.ble"] != want || uses["phone/Runs.ble"] != rootSystem {
		t.Fatalf("systems in use: %v", uses)
	}
	if ps, _ := Load(); ps[0].LastDesign != "phone/Runs.ble" {
		t.Fatalf("last design %q", ps[0].LastDesign)
	}
}

func TestMovingADesignToAnotherFolderKeepsItsReferences(t *testing.T) {
	p := registered(t)
	system, err := ble.NewDesignSystem("Brand").Bytes()
	if err != nil {
		t.Fatal(err)
	}
	brand := writeAt(t, p, "Brand.lib.ble", string(system))
	writeAt(t, p, "assets/shot.png", "png")
	design := writeAt(t, p, "Home.ble", `{"version":"1","imports":{"system":"Brand.lib.ble"},"children":[{"type":"frame","id":"f","fill":{"type":"image","url":"assets/shot.png"}}]}`)

	moveTo := func(file, rel string) string {
		t.Helper()
		to := filepath.Join(DesignDir(p.Path), filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(file, to); err != nil {
			t.Fatal(err)
		}
		if err := FollowMovedDesign(file, to); err != nil {
			t.Fatal(err)
		}
		return to
	}
	design = moveTo(design, "mobile/Home.ble")
	// The image comes along, so deleting the folder it left cannot break it.
	if err := os.RemoveAll(filepath.Join(DesignDir(p.Path), "assets")); err != nil {
		t.Fatal(err)
	}
	assertResolves(t, design)
	// The design system moving keeps the designs that import it attached.
	brand = moveTo(brand, "systems/Brand.lib.ble")
	if !load(t, design).ImportsPath(brand) {
		t.Fatalf("imports %v", load(t, design).Imports)
	}
}

func TestRenamingAnArtFileKeepsItsPlacedArtwork(t *testing.T) {
	p := registered(t)
	drawing := ble.NewArt()
	data, err := drawing.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	art := writeAt(t, p, "Logo.art.ble", string(data))
	design := writeAt(t, p, "Home.ble", `{"version":"1","imports":{"art":"Logo.art.ble"},"children":[{"type":"ref","id":"mark","ref":"art:`+drawing.Children[0].ID+`"}]}`)
	to, err := DesignRenameTarget(art, "Brand")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(to) != "Brand.art.ble" {
		t.Fatalf("renamed to %s", to)
	}
	if err := os.Rename(art, to); err != nil {
		t.Fatal(err)
	}
	if err := FollowMovedDesign(art, to); err != nil {
		t.Fatal(err)
	}
	if !load(t, design).ImportsPath(to) {
		t.Fatalf("imports %v", load(t, design).Imports)
	}
}

func TestFolderDependentsAreTheDesignsOutsideThatUseIt(t *testing.T) {
	p := registered(t)
	system, err := ble.NewDesignSystem("Kit").Bytes()
	if err != nil {
		t.Fatal(err)
	}
	writeAt(t, p, "brand/Kit.lib.ble", string(system))
	writeAt(t, p, "Imports.ble", `{"version":"1","imports":{"system":"brand/Kit.lib.ble"},"children":[]}`)
	writeAt(t, p, "web/Pictures.ble", imageDesign("../brand/assets/logo.png"))
	// Neither of these loses anything.
	writeAt(t, p, "web/Own.ble", imageDesign("assets/brand.png"))
	writeAt(t, p, "brand/Inside.ble", imageDesign("assets/logo.png"))

	got, err := FolderDependents(p, "brand")
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	if want := []string{"Imports.ble", "web/Pictures.ble"}; !slices.Equal(got, want) {
		t.Fatalf("dependents %v, want %v", got, want)
	}
}
