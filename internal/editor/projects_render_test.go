package editor

import (
	"image/png"
	"maquette/internal/projects"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestProjectsRenderedStates(t *testing.T) {
	output := os.Getenv("MAQUETTE_RENDER_PROJECTS")
	if output == "" {
		t.Skip("set MAQUETTE_RENDER_PROJECTS to save project view renders")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	previous := appPrefs.Appearance
	t.Cleanup(func() { appPrefs.Appearance = previous })
	if err := os.MkdirAll(output, 0o755); err != nil {
		t.Fatal(err)
	}
	ps := []projects.Project{{Name: "MusicBrainz", Path: "/example/musicbrainz-rs", LastDesign: "library.mqt"}, {Name: "Onevra", Path: "/example/onevra"}, {Name: "Storefront", Path: "/Volumes/Work/storefront"}}
	designs := []projects.Design{{Name: "Library redesign", Path: "/example/musicbrainz-rs/.maquette/library.mqt", Modified: time.Now().Add(-12 * time.Minute), Screens: 2}, {Name: "Component library", Path: "/example/musicbrainz-rs/.maquette/components.mqt", Modified: time.Now().Add(-25 * time.Hour)}, {Name: "Mobile exploration", Path: "/example/musicbrainz-rs/.maquette/mobile.mqt", Modified: time.Now().Add(-72 * time.Hour)}}
	for _, appearance := range []string{"dark", "light"} {
		appPrefs.Appearance = appearance
		for _, state := range []string{"home", "add", "empty", "missing", "first-run", "narrow"} {
			d := &dashboard{projects: ps, projectIndex: 0, designs: designs, projectUnavailable: map[string]bool{ps[2].Path: true}}
			width, height := 1440, 856
			switch state {
			case "add":
				d.adding = true
				d.projectName = "Onevra"
				d.projectPath = "/example/onevra"
			case "empty":
				d.projectIndex = 1
				d.designs = nil
			case "missing":
				d.projectIndex = 2
				d.designs = nil
				d.designsErr = os.ErrNotExist
			case "first-run":
				d.projects = nil
				d.projectIndex = -1
				d.designs = nil
			case "narrow":
				width, height = 980, 680
			}
			tt := ui.NewTester(d.projectsView, width, height)
			tt.Advance(250 * time.Millisecond)
			if state == "home" || state == "narrow" {
				if !tt.HasText("Resume design") || !tt.HasText("Component library") {
					t.Fatal(tt.Texts())
				}
			}
			path := filepath.Join(output, "projects-"+state+"-"+appearance+".png")
			f, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, tt.Image()); err != nil {
				f.Close()
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
}
