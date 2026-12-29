package cli

import (
	"blueline/internal/docpath"
	"blueline/internal/gitrepo"
	"bytes"
	"context"
	"encoding/base64"
	"html"
	"image"
	"image/color"
	"image/png"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// diffRepo is a throwaway git repository: write sets files in it, commit
// records them all and git runs git there.
func diffRepo(t *testing.T) (root string, write func(files map[string]string), commit func(), git func(args ...string) string) {
	t.Helper()
	root = docpath.Canonical(t.TempDir())
	git = func(args ...string) string {
		t.Helper()
		args = append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)
		out, err := gitrepo.Run(context.Background(), root, nil, args...)
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	write = func(files map[string]string) {
		t.Helper()
		writeFiles(t, root, files)
	}
	git("init", "-q")
	commit = func() {
		t.Helper()
		git("add", "-A")
		git("commit", "-qm", "x")
	}
	return root, write, commit, git
}

// diffScreen is a screen of a report: what happened to it and the colour in
// the middle of each of its pictures.
type diffScreen struct {
	status        string
	looksSame     bool
	before, after color.RGBA
}

func reportScreens(t *testing.T, dir string) map[string]diffScreen {
	t.Helper()
	page, err := os.ReadFile(filepath.Join(dir, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	heading := regexp.MustCompile(`^(.*?) <small class="(\w+)">\w+</small>( <small>looks the same</small>)?</h3>`)
	picture := regexp.MustCompile(`src="data:image/png;base64,([^"]+)" alt="[^"]* (before|after)"`)
	screens := map[string]diffScreen{}
	for _, part := range strings.Split(string(page), "<h3>")[1:] {
		m := heading.FindStringSubmatch(part)
		if m == nil {
			t.Fatalf("screen heading: %.200s", part)
		}
		s := diffScreen{status: m[2], looksSame: m[3] != ""}
		for _, p := range picture.FindAllStringSubmatch(part, -1) {
			data, err := base64.StdEncoding.DecodeString(html.UnescapeString(p[1]))
			if err != nil {
				t.Fatal(err)
			}
			img, err := png.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			middle := img.Bounds().Size().Div(2)
			c, _ := color.RGBAModel.Convert(img.At(middle.X, middle.Y)).(color.RGBA)
			if p[2] == "before" {
				s.before = c
			} else {
				s.after = c
			}
		}
		screens[m[1]] = s
	}
	return screens
}

func solidPNG(t *testing.T, c color.RGBA) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for x := range 4 {
		for y := range 4 {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

var (
	red   = color.RGBA{R: 255, A: 255}
	green = color.RGBA{G: 255, A: 255}
	blue  = color.RGBA{B: 255, A: 255}
)

func diffSystem(ink string) string {
	return `{"version":"1","variables":{"ink":{"type":"color","value":"` + ink + `"}},"children":[],
"blueline":{"schemaVersion":1,"designSystem":{"title":"System"}}}`
}

func diffFrame(id, at, fill string) string {
	return `{"type":"frame","id":"` + id + `","name":"` + id + `",` + at + `"width":40,"height":40,"fill":` + fill + `}`
}

func diffHome(frames ...string) string {
	return `{"version":"1","imports":{"sys":"System.lib.ble"},"children":[` + strings.Join(frames, ",") + `],
"blueline":{"schemaVersion":1,"designSystemAlias":"sys"}}`
}

func TestDiffShowsTheScreensThatDifferBetweenTwoRevisions(t *testing.T) {
	root, write, commit, _ := diffRepo(t)
	themed := diffFrame("themed", "", `"$sys:ink"`)
	photo := diffFrame("photo", "", `{"type":"image","url":"../art/logo.png","mode":"stretch"}`)
	linked := diffFrame("linked", "", `"#0000ff"`)
	write(map[string]string{
		"app/art/logo.png":             solidPNG(t, red),
		"app/.blueline/System.lib.ble": diffSystem("#ff0000"),
		"app/.blueline/Home.ble": diffHome(themed, photo, linked,
			diffFrame("edited", "", `"#ff0000"`),
			diffFrame("moved", `"x":0,"y":0,`, `"#ff0000"`),
			diffFrame("gone", "", `"#ff0000"`)),
	})
	commit()
	write(map[string]string{
		"app/art/logo.png":             solidPNG(t, green),
		"app/.blueline/System.lib.ble": diffSystem("#00ff00"),
		"app/.blueline/Home.ble": diffHome(themed, photo,
			strings.Replace(linked, `"width"`, `"blueline":{"link":{"to":"themed"}},"width"`, 1),
			diffFrame("edited", "", `"#0000ff"`),
			strings.Replace(diffFrame("moved", `"x":317.3,"y":91.7,`, `"#ff0000"`), `"name":"moved"`, `"name":"Renamed"`, 1),
			diffFrame("fresh", "", `"#00ff00"`)),
	})
	commit()
	// The working tree differs from both, so it must not show.
	write(map[string]string{"app/art/logo.png": solidPNG(t, blue)})

	out := t.TempDir()
	stdout, stderr, code := runCLI(t, "", "diff", "HEAD~1", "HEAD", "--project", filepath.Join(root, "app"), "--out", out)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	want := "Home.ble: changed (1 screen added, 4 screens changed, 1 screen removed)\n" +
		"System.lib.ble: changed\n" +
		"Report: " + filepath.Join(out, "index.html") + "\n"
	if stdout != want {
		t.Errorf("summary:\n%swant:\n%s", stdout, want)
	}
	screens := reportScreens(t, out)
	wantScreens := map[string]diffScreen{
		"themed": {status: "changed", before: red, after: green},
		"photo":  {status: "changed", before: red, after: green},
		"linked": {status: "changed", looksSame: true, before: blue, after: blue},
		"edited": {status: "changed", before: red, after: blue},
		"fresh":  {status: "added", after: green},
		"gone":   {status: "removed", before: red},
	}
	if !maps.Equal(screens, wantScreens) {
		t.Errorf("screens: %+v\nwant %+v", screens, wantScreens)
	}
}

func TestDiffComparesARevisionWithTheWorktreeItRunsIn(t *testing.T) {
	root, write, commit, git := diffRepo(t)
	write(map[string]string{
		".blueline/System.lib.ble": diffSystem("#ff0000"),
		".blueline/Home.ble":       diffHome(diffFrame("home", "", `"#ff0000"`)),
		".blueline/Same.ble":       diffHome(diffFrame("same", "", `"$sys:ink"`)),
	})
	commit()
	linked := filepath.Join(docpath.Canonical(t.TempDir()), "linked")
	git("worktree", "add", "-q", linked)
	writeFiles(t, linked, map[string]string{
		".blueline/Home.ble":    diffHome(diffFrame("home", "", `"#00ff00"`)),
		".blueline/New.art.ble": `{"version":"1","children":[` + diffFrame("mark", "", `"#0000ff"`) + `],"blueline":{"schemaVersion":1,"art":{}}}`,
	})
	status := git("-C", linked, "status", "--porcelain")

	t.Chdir(linked)
	out := t.TempDir()
	stdout, stderr, code := runCLI(t, "", "diff", "HEAD", "--out", out)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	want := "Home.ble: changed (1 screen changed)\n" +
		"New.art.ble: added (1 screen added)\n" +
		"Report: " + filepath.Join(out, "index.html") + "\n"
	if stdout != want {
		t.Errorf("summary:\n%swant:\n%s", stdout, want)
	}
	if after := git("-C", linked, "status", "--porcelain"); after != status {
		t.Errorf("git status changed from %q to %q", status, after)
	}

	stdout, _, code = runCLI(t, "", "diff", "HEAD", "--project", root, "--out", t.TempDir())
	if code != 0 || !strings.HasPrefix(stdout, "No design changes\n") {
		t.Errorf("the main worktree is as committed: exit %d, %q", code, stdout)
	}
}

func TestDiffReportsWhatItCannotCompare(t *testing.T) {
	root, write, commit, _ := diffRepo(t)
	write(map[string]string{
		".blueline/System.lib.ble": diffSystem("#ff0000"),
		".blueline/Bad.ble":        diffHome(diffFrame("bad", "", `"#ff0000"`)),
		".blueline/Good.ble":       `{"version":"1","children":[` + diffFrame("good", "", `"#ff0000"`) + `]}`,
	})
	commit()
	write(map[string]string{
		".blueline/Bad.ble":  `{"version":`,
		".blueline/Good.ble": `{"version":"1","children":[` + diffFrame("good", "", `"#00ff00"`) + `]}`,
	})

	out := t.TempDir()
	stdout, _, code := runCLI(t, "", "diff", "HEAD", "--project", root, "--out", out)
	if code != 1 {
		t.Errorf("an unreadable design: exit %d, want 1", code)
	}
	for _, want := range []string{"Bad.ble: changed\n  error: after: ", "Good.ble: changed (1 screen changed)\n"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("summary lacks %q:\n%s", want, stdout)
		}
	}
	if screens := reportScreens(t, out); len(screens) != 1 || screens["good"].after != green {
		t.Errorf("only the readable design has screens: %+v", screens)
	}

	missing := filepath.Join(t.TempDir(), "report")
	_, stderr, code := runCLI(t, "", "diff", "no-such-branch", "--project", root, "--out", missing)
	if code != 1 || !strings.Contains(stderr, `unknown revision "no-such-branch"`) {
		t.Errorf("unknown revision: exit %d, %q", code, stderr)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Errorf("a failed diff left a report folder: %v", err)
	}
}
