package editor

// dashboard.go implements the document dashboard. It lists
// autosaved drafts (open, unsaved documents) and recent files with live
// previews, offers list/grid views, sorting and search, and actions per
// document. Recents are kept in our own store so a single entry can be
// removed without touching its file.

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"maquette/internal/appdata"
	"maquette/internal/errreport"
	"maquette/internal/mqt"
	"maquette/internal/projects"
	"maquette/internal/render"
	"maquette/internal/session"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

type recentEntry struct {
	Path   string    `json:"path"`
	Opened time.Time `json:"opened"`
}

func recentsPath() (string, error) {
	dir, err := appdata.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "recents.json"), nil
}

func loadRecents() []recentEntry {
	path, err := recentsPath()
	if err != nil {
		return nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var es []recentEntry
	if err := json.Unmarshal(raw, &es); err != nil {
		errreport.Capture(fmt.Errorf("read recents.json: %w", err))
		return nil
	}
	return es
}

func saveRecents(es []recentEntry) {
	path, err := recentsPath()
	if err != nil {
		return
	}
	saveAppJSON(path, es)
}

func addRecent(path string) {
	if path == "" {
		return
	}
	es := []recentEntry{{Path: path, Opened: time.Now()}}
	for _, e := range loadRecents() {
		if e.Path != path {
			es = append(es, e)
		}
	}
	if len(es) > 60 {
		es = es[:60]
	}
	saveRecents(es)
}

func removeRecent(path string) {
	var es []recentEntry
	for _, e := range loadRecents() {
		if e.Path != path {
			es = append(es, e)
		}
	}
	saveRecents(es)
}

// renderDocPreview renders d scaled into w×h device pixels, white on
// transparent, via a headless view so it shares the editor's painter.
func renderDocPreview(d *mqt.Document, w, h int) *image.RGBA {
	return session.RenderOffscreen(float64(w), float64(h), ui.RGB(255, 255, 255), func(p *ui.Painter, r ui.Rect) {
		laid := d.Layout(render.Measurer{Painter: p})
		b, ok := laid.Bounds()
		if !ok || b.W <= 0 || b.H <= 0 {
			return
		}
		s := min(float64(r.W-16)/b.W, float64(r.H-16)/b.H, 1)
		tx := r.X + (r.W-float32(b.W*s))/2 - float32(b.X*s)
		ty := r.Y + (r.H-float32(b.H*s))/2 - float32(b.Y*s)
		p.Transform(ui.Scaling(float32(s), float32(s)).Then(ui.Translation(tx, ty)), 0, 0, func() {
			render.Draw(d, p, laid.Boxes, laid.Roots, render.Measurer{Painter: p}, render.NewImageCache(), s)
		})
	})
}

type docThumb struct {
	img *ui.Bitmap
	mod time.Time
}

type docCard struct {
	doc      *mygo.Document[*mqt.Document] // non-nil: a live open document (draft)
	path     string
	name     string
	opened   time.Time
	mod      time.Time
	edited   bool
	conflict bool
	missing  bool
}

type dashboard struct {
	fontsDismissed     map[string]bool // project paths whose missing-fonts notice was closed
	win                *mygo.Window
	grid               bool
	byName             bool
	search             string
	thumbs             map[string]*docThumb
	projects           []projects.Project
	projectIndex       int
	projectSearch      string
	projectName        string
	projectPath        string
	projectError       string
	adding             bool
	settings           bool
	projectBusy        bool
	projectUnavailable map[string]bool
	documents          bool
	projectUpdates     chan projects.Project
	projectStop        chan struct{}
	designs            []projects.Design
	designsErr         error
	designsLoading     bool
	systemDialog       systemDocumentDialog
	libs               librarySection
	projectLibs        projectLibraries
	updateBadges       updateBadges
	cli                cliInstall
}

var dash *dashboard

func openDashboard() {
	if dash != nil && !dash.win.IsDestroyed() {
		dash.win.Focus()
		return
	}
	registered, err := projects.Load()
	if err != nil {
		reportError(err)
	}
	d := &dashboard{grid: true, thumbs: map[string]*docThumb{}, projects: registered, projectIndex: -1}
	dash = d
	d.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     "Maquette",
		Width:     1440,
		Height:    900,
		MinWidth:  900,
		MinHeight: 620,
		Content: ui.View(func(c *ui.Context) {
			d.view(c)
		}),
	})
	d.projectUpdates = make(chan projects.Project, 1)
	d.projectStop = make(chan struct{})
	d.win.OnClosed(func() { close(d.projectStop); d.cli.closed = true })
	d.cli.refresh(d.win)
	go func() {
		defer errreport.Recover()
		projects.WatchDesigns(d.projectUpdates, d.projectStop, 2*time.Second, func(p projects.Project, designs []projects.Design, err error) {
			d.win.Update(func() {
				if d.projectIndex >= 0 && d.projectIndex < len(d.projects) && d.projects[d.projectIndex].Path == p.Path {
					d.designs, d.designsErr, d.designsLoading = designs, err, false
					if d.projectUnavailable == nil {
						d.projectUnavailable = map[string]bool{}
					}
					d.projectUnavailable[p.Path] = err != nil
					d.refreshProjectAvailability()
				}
			})
		})
	}()
	d.libs.refresh(true)
	d.selectProject(projects.LoadSelected(registered))
}

func (d *dashboard) selectProject(index int) {
	d.projectIndex = index
	d.projectError = ""
	selected := ""
	if index >= 0 && index < len(d.projects) {
		selected = d.projects[index].Path
	}
	if err := projects.SaveSelected(selected); err != nil {
		d.projectError = err.Error()
	}
	d.designs, d.designsErr = nil, nil
	d.designsLoading = index >= 0
	if d.projectUpdates == nil {
		return
	}
	p := projects.Project{}
	if index >= 0 && index < len(d.projects) {
		p = d.projects[index]
	}
	select {
	case <-d.projectUpdates:
	default:
	}
	d.projectUpdates <- p
}

func (d *dashboard) cards() []docCard {
	var cards []docCard
	openPaths := map[string]bool{}
	for _, doc := range docs.Documents() {
		st := doc.State()
		p := st.Path
		openPaths[p] = true
		var mod time.Time
		if p != "" {
			if fi, err := os.Stat(p); err == nil {
				mod = fi.ModTime()
			} else {
				st.Deleted = true
			}
		}
		cards = append(cards, docCard{
			doc: doc, path: p, name: st.Name,
			edited: st.Edited, conflict: st.Conflict,
			missing: st.Deleted, mod: mod, opened: time.Now(),
		})
	}
	for _, e := range loadRecents() {
		if openPaths[e.Path] {
			continue
		}
		name := filepath.Base(e.Path)
		c := docCard{path: e.Path, name: name, opened: e.Opened}
		if fi, err := os.Stat(e.Path); err == nil {
			c.mod = fi.ModTime()
		} else {
			c.missing = true
		}
		cards = append(cards, c)
	}
	q := strings.ToLower(strings.TrimSpace(d.search))
	if q != "" {
		var keep []docCard
		for _, c := range cards {
			if strings.Contains(strings.ToLower(c.name), q) ||
				strings.Contains(strings.ToLower(c.path), q) {
				keep = append(keep, c)
			}
		}
		cards = keep
	}
	if d.byName {
		sort.SliceStable(cards, func(i, j int) bool {
			return strings.ToLower(cards[i].name) < strings.ToLower(cards[j].name)
		})
	} else {
		sort.SliceStable(cards, func(i, j int) bool {
			a, b := cards[i].opened, cards[j].opened
			if a.Equal(b) {
				return cards[i].mod.After(cards[j].mod)
			}
			return a.After(b)
		})
	}
	return cards
}

func (d *dashboard) view(c *ui.Context) {
	if !d.documents {
		d.projectsView(c)
		return
	}
	applyAppearance(c)
	ui.Column(c).Grow(1).FillHeight().Padding(24).Gap(16).Children(func() {
		ui.Row(c).Gap(10).FillWidth().Children(func() {
			components.Text(c, "MAQUETTE").Bold()
			components.Button(c, "Projects", components.ButtonSecondary).OnClick(func() { d.documents = false })
			ui.Column(c).Grow(1)
			components.TextBox(c, &d.search, components.TextBoxOptions{}).Placeholder("Search documents…").Width(220)
			components.Button(c, "New Document", components.ButtonPrimary).OnClick(func() {
				docs.New()
			})
			components.Button(c, "Open…", components.ButtonSecondary).OnClick(func() {
				if err := openDesignDialog(d.win, d.selectedProject()); err != nil {
					reportError(err)
				}
			})
		})

		ui.Row(c).Gap(12).FillWidth().Children(func() {
			if d.grid {
				components.Button(c, "▦ Grid", components.ButtonPrimary).OnClick(func() { d.grid = true })
				components.Button(c, "☰ List", components.ButtonSecondary).OnClick(func() { d.grid = false })
			} else {
				components.Button(c, "▦ Grid", components.ButtonSecondary).OnClick(func() { d.grid = true })
				components.Button(c, "☰ List", components.ButtonPrimary).OnClick(func() { d.grid = false })
			}
			sortLabel := "Sort: Recent"
			if d.byName {
				sortLabel = "Sort: Name"
			}
			components.Button(c, sortLabel, components.ButtonSecondary).OnClick(func() {
				d.byName = !d.byName
			})
			ui.Column(c).Grow(1)
		})

		cards := d.cards()
		if len(cards) == 0 {
			ui.Column(c).Grow(1).Center().Children(func() {
				components.Text(c, "No documents yet")
				components.Text(c, "Create a new document or open a .mqt file.").Wrap()
			})
			return
		}
		ui.Scroll(c).Grow(1).FillWidth().Children(func() {
			if d.grid {
				d.gridCards(c, cards)
			} else {
				d.listCards(c, cards)
			}
		})
	})
}

func (d *dashboard) gridCards(c *ui.Context, cards []docCard) {
	ui.Row(c).Wrap().Gap(14).FillWidth().Children(func() {
		for _, card := range cards {
			ui.Column(c).Width(190).Gap(6).Children(func() {
				d.cardBody(c, card, 190, 120)
			})
		}
	})
}

func (d *dashboard) listCards(c *ui.Context, cards []docCard) {
	ui.Column(c).Gap(8).FillWidth().Children(func() {
		for _, card := range cards {
			ui.Row(c).Gap(12).FillWidth().AlignItems(ui.Center).Children(func() {
				d.cardBody(c, card, 72, 48)
				ui.Column(c).Gap(2).Grow(1).Children(func() {
					components.Text(c, card.name)
					components.Text(c, card.path).Wrap()
				})
				d.badges(c, card)
				components.Button(c, "Open", components.ButtonSecondary).OnClick(func() {
					d.openCard(card)
				})
			})
		}
	})
}

// cardBody draws the preview thumbnail and meta, wired for click and
// context-menu actions.
func (d *dashboard) cardBody(c *ui.Context, card docCard, w, h float32) {
	ui.Column(c).Width(w).Gap(4).Children(func() {
		preview := ui.Column(c).Width(w).Height(h).Background(ui.RGB(244, 245, 248)).
			Radius(8).Border(1, ui.RGB(210, 213, 220)).Clip().Center()
		preview.Children(func() {
			if img := d.thumbFor(card); img != nil {
				ui.Image(c, img).Size(w-2, h-2)
			} else {
				components.Text(c, "No preview")
			}
		})
		preview.ContextMenu(func(m *ui.Menu) {
			if m.Item("Open").Chosen() {
				d.openCard(card)
			}
			if card.doc != nil {
				if m.Item("Close Document").Chosen() {
					card.doc.Close()
				}
			} else {
				if m.Item("Remove from Recents").Chosen() {
					removeRecent(card.path)
					delete(d.thumbs, card.path)
				}
				if m.Item("Copy File Path").Chosen() {
					c.WriteClipboard(card.path)
				}
			}
		})
		if preview.Clicked() {
			d.openCard(card)
		}
		ui.Column(c).Gap(1).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				components.Text(c, card.name)
				d.badges(c, card)
			})
			meta := filepath.Dir(card.path)
			if card.path == "" {
				meta = "Unsaved draft"
			}
			components.Text(c, meta).Wrap()
		})
	})
}

func (d *dashboard) badges(c *ui.Context, card docCard) {
	if card.edited {
		components.Badge(c, "Edited", components.BadgeOptions{})
	}
	if card.conflict {
		components.Badge(c, "Conflict", components.BadgeOptions{})
	}
	if card.missing {
		components.Badge(c, "Missing", components.BadgeOptions{})
	}
	if card.doc != nil && card.path == "" {
		components.Badge(c, "Draft", components.BadgeOptions{})
	}
}

func (d *dashboard) openCard(card docCard) {
	if card.doc != nil {
		if w := card.doc.Window(); w != nil {
			card.doc.Select()
			w.Focus()
		}
		return
	}
	if card.missing {
		reportError(os.ErrNotExist)
		return
	}
	if _, err := docs.Open(card.path); err != nil {
		reportError(err)
		return
	}
	addRecent(card.path)
}

func (d *dashboard) thumbFor(card docCard) *ui.Bitmap {
	key := card.path
	if key == "" && card.doc != nil {
		key = "draft:" + card.doc.State().Name
	}
	t := d.thumbs[key]
	mod := card.mod
	if card.doc != nil {
		mod = time.Now().Truncate(time.Second)
	}
	if t != nil && t.mod.Equal(mod) {
		return t.img
	}
	var doc *mqt.Document
	if card.doc != nil {
		doc = card.doc.Content()
	} else {
		f, err := os.Open(card.path)
		if err != nil {
			d.thumbs[key] = &docThumb{mod: mod}
			return nil
		}
		doc, err = mqt.Parse(f, filepath.Dir(card.path))
		f.Close()
		if err != nil {
			d.thumbs[key] = &docThumb{mod: mod}
			return nil
		}
	}
	img := renderDocPreview(doc, int(190*2), int(120*2))
	bmp := ui.NewBitmap(img)
	d.thumbs[key] = &docThumb{img: bmp, mod: mod}
	return bmp
}

func reportError(err error) {
	if err != nil {
		errreport.Capture(err)
		mygo.Dialog.Error("Maquette", err.Error())
	}
}

func (d *dashboard) chooseProjectFolder() string {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: d.win, Title: "Choose project folder", Directory: true})
	if err != nil {
		if !errors.Is(err, mygo.ErrCanceled) {
			reportError(err)
		}
		return ""
	}
	if len(paths) == 0 {
		return ""
	}
	return paths[0]
}

func projectButton(c *ui.Context, label string, icon *ui.SVG, variant components.ButtonVariant) ui.Element {
	b := components.Button(c, "", variant).Label(label).Height(36).Padding(0, 12)
	b.Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if icon != nil {
				components.Icon(c, icon).Size(16, 16)
			}
			components.Text(c, label).FontSize(13).SingleLine()
		})
	})
	return b
}

func (d *dashboard) beginAddProject() {
	d.adding, d.projectName, d.projectPath, d.projectError = true, "", "", ""
}

func (d *dashboard) projectsView(c *ui.Context) {
	applyAppearance(c)
	colors := appPalette(c)
	width, _ := c.Size()
	sidebar := float32(344)
	if width < 1100 {
		sidebar = 280
	}
	d.libs.refresh(false)
	libraryUpdates := d.updateBadges.count(d.projects, d.libs.store, d.libs.storeReady)
	ui.Column(c).Grow(1).FillHeight().Gap(0).Background(colors.bg).Children(func() {
		ui.Row(c).Height(80).FillWidth().Padding(0, 40).Gap(16).AlignItems(ui.Center).Background(colors.panel).Children(func() {
			components.Text(c, "M A Q U E T T E").Bold().FontSize(15)
			ui.Box(c).Grow(1)
			components.TextBox(c, &d.projectSearch, components.TextBoxOptions{}).Placeholder("Search projects…").Label("Search projects").Width(min(320, max(180, width-680))).Height(36)
			projectButton(c, "Documents", nil, components.ButtonSecondary).OnClick(func() { d.documents = true })
			projectButton(c, "Settings", lucide.Settings(), components.ButtonSecondary).OnClick(openSettings)
			if !d.adding {
				projectButton(c, "Add project", lucide.Plus(), components.ButtonPrimary).OnClick(d.beginAddProject)
			}
		})
		ui.Box(c).FillWidth().Height(1).Background(colors.border)
		d.cliUpdateNotice(c, colors)
		ui.Row(c).Grow(1).FillWidth().Gap(0).Children(func() {
			ui.Column(c).Width(sidebar).FillHeight().Padding(32, 20).Gap(24).Background(colors.panel).Children(func() {
				ui.Column(c).Padding(0, 8).Gap(7).Children(func() {
					components.Text(c, "Projects").Bold().FontSize(24)
					components.Text(c, projectCount(len(d.projects))).TextColor(colors.muted).FontSize(13)
				})
				ui.Scroll(c).Height(min(360, float32(max(1, len(d.projects)))*90)).FillWidth().Children(func() {
					ui.Column(c).FillWidth().Gap(8).Children(func() {
						q := strings.ToLower(strings.TrimSpace(d.projectSearch))
						found := false
						for i, p := range d.projects {
							if q != "" && !strings.Contains(strings.ToLower(p.Name), q) && !strings.Contains(strings.ToLower(p.Path), q) {
								continue
							}
							found = true
							i, p := i, p
							face := colors.panel
							border := ui.Transparent
							if i == d.projectIndex {
								face = colors.selected
								border = colors.accent.Alpha(.55)
							}
							ui.Column(c.Key(p.Path)).FillWidth().Gap(8).Padding(14).Radius(8).Background(face).Border(1, border).Children(func() {
								ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
									tint := colors.muted
									if i == d.projectIndex {
										tint = colors.accent
									}
									components.Icon(c, lucide.Folder()).Size(18, 18).TextColor(tint)
									components.Button(c, p.Name, components.ButtonGhost).Padding(0).MinWidth(0).Grow(1).AlignItems(ui.Start).Justify(ui.Start).TextAlign(ui.Start).FontSize(14).OnClick(func() { d.selectProject(i) })
									components.IconButton(c, lucide.Ellipsis(), "Actions for "+p.Name, components.IconButtonCompact).PopoverMenuButton(func(m *ui.Menu) { d.projectMenu(m, i) })
								})
								components.Text(c, displayProjectPath(p.Path)).FontSize(12).TextColor(colors.muted).SingleLine()
								if d.projectUnavailable[p.Path] {
									components.Text(c, "Folder unavailable").FontSize(12).TextColor(c.Theme().Warning)
								}
								if n := libraryUpdates[p.Path]; n > 0 {
									components.Badge(c, updateCountLabel(n), components.BadgeOptions{Tone: components.BadgeAccent})
								}
							})
						}
						if !found {
							label := "No projects match your search."
							if len(d.projects) == 0 {
								label = "No projects yet. Add a folder to get started."
							}
							components.Text(c, label).Wrap().TextColor(colors.muted)
						}
					})
				})
				ui.Scroll(c).Grow(1).FillWidth().Children(func() { d.librariesView(c) })
				ui.Column(c).Padding(0, 8).Gap(10).Children(func() {
					components.Icon(c, lucide.HardDrive()).Size(16, 16).TextColor(colors.muted)
					components.Text(c, "Your projects, on your disk").FontSize(13)
					components.Text(c, "Designs stay with each project.").Wrap().FontSize(12).TextColor(colors.muted)
				})
			})
			ui.Box(c).Width(1).FillHeight().Background(colors.border)
			ui.Scroll(c).Grow(1).FillHeight().Children(func() {
				ui.Column(c).FillWidth().MinHeight(650).Padding(36, 40).Gap(28).Children(func() { d.projectDetail(c) })
			})
		})
	})
	d.addProjectDialog(c)
	d.projectSettingsDialog(c)
	d.newLibraryDialog(c)
	d.deleteLibraryDialog(c)
	d.systemDialog.view(c, func() {
		d.systemDialog.create(d.win, func(path string) { d.openProjectDesign(path); d.selectProject(d.projectIndex) })
	})
}

func projectCount(n int) string {
	if n == 1 {
		return "1 project"
	}
	return fmt.Sprintf("%d projects", n)
}

func displayProjectPath(path string) string {
	// The stored path stays absolute; abbreviate the home directory only for display.
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(path, home+string(filepath.Separator)) {
		return "~" + strings.TrimPrefix(path, home)
	}
	return path
}

func (d *dashboard) projectMenu(m *ui.Menu, index int) {
	if m.Item("New design system").Chosen() {
		d.systemDialog = newSystemDocumentDialog(d.projects[index])
	}
	if m.Item("Project settings").Chosen() {
		d.selectProject(index)
		d.projectName = d.projects[index].Name
		d.projectError = ""
		d.settings = true
	}
	if m.Item("Open folder").Chosen() {
		d.openProjectFolder(d.projects[index].Path)
	}
	if m.Item("Locate folder…").Chosen() {
		d.relocateProject(index)
	}
	if m.Item("Remove from projects").Chosen() {
		d.removeProject(index)
	}
}

func (d *dashboard) projectDetail(c *ui.Context) {
	colors := appPalette(c)
	if d.projectIndex < 0 || d.projectIndex >= len(d.projects) {
		ui.Column(c).FillWidth().Padding(24).Gap(16).Children(func() {
			components.Icon(c, lucide.Folder()).Size(32, 32).TextColor(colors.accent)
			components.Text(c, "Your projects, on your disk").Bold().FontSize(24)
			components.Text(c, "Choose a project folder to keep your designs alongside your code.").Wrap().TextColor(colors.muted)
			projectButton(c, "Add your first project", lucide.Plus(), components.ButtonPrimary).OnClick(d.beginAddProject)
		})
		return
	}
	p := d.projects[d.projectIndex]
	ui.Row(c).FillWidth().Gap(16).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(8).Children(func() {
			components.Text(c, p.Name).FontSize(28).Bold().Wrap()
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				components.Icon(c, lucide.Folder()).Size(14, 14).TextColor(colors.muted)
				components.Text(c, displayProjectPath(p.Path)).FontSize(13).TextColor(colors.muted).Wrap()
			})
		})
		ui.Column(c).Gap(8).Children(func() {
			projectButton(c, "Open folder", lucide.ArrowUpRight(), components.ButtonSecondary).OnClick(func() { d.openProjectFolder(p.Path) })
			components.Button(c, "New design system", components.ButtonSecondary).Disabled(d.projectBusy).OnClick(func() { d.systemDialog = newSystemDocumentDialog(p) })
		})
	})
	if d.projectError != "" {
		components.Text(c, d.projectError).Wrap().TextColor(c.Theme().Danger)
	}
	if d.designsLoading {
		components.Text(c, "Loading designs…").TextColor(colors.muted)
		return
	}
	if d.designsErr != nil {
		d.projectState(c, "Project folder unavailable", "Reconnect your drive or locate the folder to reopen your designs.", true)
		components.Text(c, d.designsErr.Error()).Wrap().FontSize(12).TextColor(colors.muted)
		return
	}
	if len(d.designs) == 0 {
		d.projectState(c, "Your project is ready", "Create your first design. It will be saved in "+filepath.Base(p.Path)+"/.maquette/.", false)
	} else {
		for _, design := range d.designs {
			if filepath.Base(design.Path) == p.LastDesign && design.Err == nil {
				ui.Row(c).FillWidth().Gap(18).Padding(24).Radius(8).Background(colors.panel).Border(1, c.Theme().Border).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(48, 48).Radius(8).Background(colors.selected).Center().Children(func() { components.Icon(c, lucide.PanelsTopLeft()).Size(24, 24).TextColor(colors.accent) })
					ui.Column(c).Grow(1).MinWidth(0).Gap(7).Children(func() {
						components.Text(c, "CONTINUE WHERE YOU LEFT OFF").FontSize(10).TextColor(colors.muted)
						components.Text(c, design.Name).FontSize(18).Bold().Wrap()
						components.Text(c, fmt.Sprintf("Edited %s · %d screens", projectModified(design.Modified), design.Screens)).FontSize(12).TextColor(colors.muted)
					})
					projectButton(c, "Resume design", lucide.ArrowRight(), components.ButtonPrimary).OnClick(func() { d.resumeProject(p, design.Path) })
				})
				break
			}
		}
		d.missingFontsNotice(c, p.Path)
		for _, section := range []struct {
			title  string
			system bool
		}{{"Designs", false}, {"Design systems", true}} {
			var designs []projects.Design
			for _, design := range d.designs {
				if design.System == section.system {
					designs = append(designs, design)
				}
			}
			if section.system && len(designs) == 0 {
				continue
			}
			ui.Column(c).FillWidth().Gap(16).Children(func() {
				ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
					components.Text(c, section.title).Bold().FontSize(18)
					components.Text(c, strconv.Itoa(len(designs))).FontSize(12).TextColor(colors.muted)
					ui.Box(c).Grow(1)
					if !section.system {
						projectButton(c, "Import design", lucide.Download(), components.ButtonSecondary).Disabled(d.projectBusy).OnClick(d.importDesignDialog)
						projectButton(c, "New design", lucide.Plus(), components.ButtonSecondary).Disabled(d.projectBusy).OnClick(d.newProjectDesign)
					}
				})
				ui.Column(c).FillWidth().Children(func() {
					ui.Row(c).FillWidth().Padding(8, 14).Gap(16).Children(func() {
						components.Text(c, "NAME").FontSize(10).TextColor(colors.muted).Grow(1)
						components.Text(c, "MODIFIED").FontSize(10).TextColor(colors.muted).Width(140)
						ui.Box(c).Width(24)
					})
					for _, design := range designs {
						ui.Column(c.Key(design.Path)).FillWidth().Children(func() {
							ui.Row(c).FillWidth().MinHeight(84).Padding(0, 14).Gap(16).AlignItems(ui.Center).Children(func() {
								components.Icon(c, lucide.FilePenLine()).Size(21, 21).TextColor(colors.muted)
								ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
									components.Button(c, design.Name, components.ButtonGhost).Padding(0).AlignItems(ui.Start).Justify(ui.Start).TextAlign(ui.Start).FontSize(14).Disabled(design.Err != nil).OnClick(func() { d.openProjectDesign(design.Path) })
									components.Text(c, filepath.Base(design.Path)).FontSize(12).TextColor(colors.muted)
									if design.System {
										components.Button(c, "New design using this system", components.ButtonGhost).FontSize(12).Disabled(design.Err != nil).OnClick(func() { d.systemDialog = newDesignUsingSystemDialog(p, design.Path) })
									}
									if design.Err != nil {
										components.Text(c, "Unavailable: "+design.Err.Error()).Wrap().FontSize(12).TextColor(c.Theme().Warning)
									}
									d.missingFontsLine(c, design)
								})
								components.Text(c, projectModified(design.Modified)).Width(140).FontSize(12).TextColor(colors.muted)
								components.IconButton(c, lucide.Ellipsis(), "Actions for "+design.Name, components.IconButtonCompact).PopoverMenuButton(func(m *ui.Menu) {
									if m.Item("Open design").Disabled(design.Err != nil).Chosen() {
										d.openProjectDesign(design.Path)
									}
									if m.Item("Show in folder").Chosen() {
										d.openProjectFolder(filepath.Dir(design.Path))
									}
									if m.Item("Copy file path").Chosen() {
										c.WriteClipboard(design.Path)
									}
								})
							})
							ui.Box(c).FillWidth().Height(1).Background(colors.border)
						})
					}
				})
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					components.Icon(c, lucide.FolderClosed()).Size(14, 14).TextColor(colors.muted)
					components.Text(c, "Saved in "+filepath.Base(p.Path)+"/.maquette").FontSize(12).TextColor(colors.muted)
				})
			})
		}
	}
	d.projectLibrariesView(c, p)
	ui.Box(c).Grow(1).MinHeight(24)
	ui.Column(c).FillWidth().Gap(16).Children(func() {
		ui.Box(c).FillWidth().Height(1).Background(colors.border)
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			components.Icon(c, lucide.HardDrive()).Size(15, 15).TextColor(colors.muted)
			components.Text(c, "Designs stored locally").FontSize(12).TextColor(colors.muted)
			ui.Box(c).Grow(1)
			components.Button(c, "Project settings", components.ButtonGhost).FontSize(12).TextColor(colors.muted).OnClick(func() { d.projectName = p.Name; d.projectError = ""; d.settings = true })
		})
	})
}

func projectModified(t time.Time) string {
	if t.IsZero() {
		return "Unknown"
	}
	elapsed := time.Since(t)
	if elapsed < time.Minute {
		return "Just now"
	}
	if elapsed < time.Hour {
		return fmt.Sprintf("%d minutes ago", int(elapsed.Minutes()))
	}
	if elapsed < 24*time.Hour {
		return fmt.Sprintf("%d hours ago", int(elapsed.Hours()))
	}
	if elapsed < 48*time.Hour {
		return "Yesterday"
	}
	return t.Format("Jan 2, 2006")
}

func (d *dashboard) projectState(c *ui.Context, title, description string, missing bool) {
	colors := appPalette(c)
	ui.Column(c).FillWidth().Padding(24).Gap(24).Radius(8).Background(colors.panel).Border(1, colors.border).Children(func() {
		icon := lucide.FilePlus()
		tint := colors.accent
		if missing {
			icon = lucide.FolderSearch()
			tint = c.Theme().Warning
		}
		ui.Column(c).Gap(12).Padding(12, 0).Children(func() {
			components.Icon(c, icon).Size(28, 28).TextColor(tint)
			components.Text(c, title).Bold().FontSize(18)
			components.Text(c, description).Wrap().TextColor(colors.muted).FontSize(13)
		})
		ui.Row(c).Gap(16).Wrap().Children(func() {
			if missing {
				projectButton(c, "Locate folder", lucide.FolderOpen(), components.ButtonPrimary).OnClick(func() { d.relocateProject(d.projectIndex) })
				components.Button(c, "Remove from projects", components.ButtonGhost).OnClick(func() { d.removeProject(d.projectIndex) })
			} else {
				projectButton(c, "New design", lucide.Plus(), components.ButtonPrimary).Disabled(d.projectBusy).OnClick(d.newProjectDesign)
				components.Button(c, "Import design", components.ButtonGhost).Disabled(d.projectBusy).OnClick(d.importDesignDialog)
			}
		})
	})
}

func (d *dashboard) addProjectDialog(c *ui.Context) {
	colors := appPalette(c)
	_, height := c.Size()
	padding, gap := float32(32), float32(28)
	if height < 700 {
		padding, gap = 24, 20
	}
	components.Dialog(c, &d.adding, components.DialogOptions{Label: "Add a project"}, func(panel ui.Element) {
		panel.Width(640).Padding(padding).Gap(gap).Background(colors.panel).Radius(12)
		ui.Column(c).FillWidth().Gap(12).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				components.Text(c, "Add a project").FontSize(24).Bold().Grow(1)
				components.IconButton(c, lucide.X(), "Close Add project", components.IconButtonCompact).OnClick(func() { d.adding = false })
			})
			components.Text(c, "Choose your project folder. Your designs will live alongside your code, inside .maquette.").Wrap().TextColor(colors.muted)
		})
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			components.Text(c, "Project folder").FontSize(13)
			ui.Row(c).FillWidth().Gap(12).Padding(16).Border(1, c.Theme().Border).Radius(8).Background(colors.bg).AlignItems(ui.Center).Children(func() {
				components.Icon(c, lucide.Folder()).Size(22, 22).TextColor(colors.accent)
				ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
					name := "Choose a project folder"
					if d.projectPath != "" {
						name = filepath.Base(d.projectPath)
					}
					components.Text(c, name)
					components.Text(c, displayProjectPath(d.projectPath)).Wrap().FontSize(12).TextColor(colors.muted)
				})
				components.Button(c, "Change…", components.ButtonOutline).Height(32).OnClick(func() {
					if path := d.chooseProjectFolder(); path != "" {
						d.projectPath = path
						d.projectName = filepath.Base(path)
					}
				})
			})
		})
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			components.Text(c, "Project name").FontSize(13)
			components.TextBox(c, &d.projectName, components.TextBoxOptions{}).Placeholder("Project name").Label("Project name").FillWidth().Height(42)
		})
		ui.Column(c).FillWidth().Gap(14).Padding(20).Background(colors.bg).Border(1, colors.border).Radius(8).Children(func() {
			text := "Choose a folder to preview storage"
			if d.projectPath != "" {
				text = filepath.Base(d.projectPath) + "/.maquette/"
			}
			ui.Row(c).Gap(8).Children(func() {
				components.Icon(c, lucide.FolderClosed()).Size(16, 16).TextColor(colors.accent)
				components.Text(c, text)
			})
			components.Text(c, "This folder will be created in your project to hold designs and their assets.").Wrap().TextColor(colors.muted).FontSize(13)
		})
		components.Text(c, "Already has a .maquette folder? We'll open the designs that are there.").Wrap().TextColor(colors.muted).FontSize(12)
		if d.projectError != "" {
			components.Text(c, d.projectError).Wrap().TextColor(c.Theme().Danger)
		}
		ui.Column(c).FillWidth().Gap(20).Children(func() {
			ui.Box(c).FillWidth().Height(1).Background(colors.border)
			ui.Row(c).FillWidth().Justify(ui.End).Gap(10).Children(func() {
				components.Button(c, "Cancel", components.ButtonSecondary).Height(38).OnClick(func() { d.adding = false })
				components.Button(c, "Add project", components.ButtonPrimary).Height(38).OnClick(func() {
					ps, i, err := projects.Register(d.projects, d.projectName, d.projectPath)
					if err != nil {
						d.projectError = err.Error()
						return
					}
					d.projects = ps
					d.projectSearch = ""
					d.selectProject(i)
					d.adding = false
				})
			})
		})
	})
}

func (d *dashboard) projectSettingsDialog(c *ui.Context) {
	components.Dialog(c, &d.settings, components.DialogOptions{Label: "Project settings"}, func(panel ui.Element) {
		panel.Width(480).Padding(28).Gap(20).Background(appPalette(c).panel)
		components.Text(c, "Project settings").Bold().FontSize(22)
		components.Text(c, "Project name")
		components.TextBox(c, &d.projectName, components.TextBoxOptions{}).Label("Project name").FillWidth()
		if d.projectError != "" {
			components.Text(c, d.projectError).Wrap().TextColor(c.Theme().Danger)
		}
		components.Text(c, "Removing a project only removes it from this list. Your files stay on disk.").Wrap().FontSize(12).TextColor(c.Theme().TextMuted)
		ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
			components.Button(c, "Locate folder…", components.ButtonSecondary).OnClick(func() { d.relocateProject(d.projectIndex) })
			components.Button(c, "Remove from projects", components.ButtonSecondary).OnClick(func() { d.removeProject(d.projectIndex) })
		})
		ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
			components.Button(c, "Cancel", components.ButtonSecondary).OnClick(func() { d.settings = false })
			components.Button(c, "Save", components.ButtonPrimary).OnClick(func() {
				ps, err := projects.Rename(d.projects, d.projectIndex, d.projectName)
				if err != nil {
					d.projectError = err.Error()
					return
				}
				d.projects = ps
				d.settings = false
			})
		})
	})
}

func (d *dashboard) openProjectFolder(path string) {
	if err := mygo.Shell.OpenPath(path); err != nil {
		d.projectError = err.Error()
	}
}

func (d *dashboard) relocateProject(index int) {
	if path := d.chooseProjectFolder(); path != "" {
		ps, err := projects.Relink(d.projects, index, path)
		if err != nil {
			d.projectError = err.Error()
			return
		}
		d.projects = ps
		d.selectProject(index)
	}
}

func (d *dashboard) removeProject(index int) {
	if index < 0 || index >= len(d.projects) {
		return
	}
	next := append([]projects.Project(nil), d.projects[:index]...)
	next = append(next, d.projects[index+1:]...)
	if err := projects.Save(next); err != nil {
		d.projectError = err.Error()
		return
	}
	d.projects = next
	d.settings = false
	d.selectProject(projects.LoadSelected(next))
}

func (d *dashboard) newProjectDesign() {
	d.runProjectDesignOperation(func(p projects.Project) (string, error) { return projects.CreateDesign(p) })
}

func (d *dashboard) importDesignDialog() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: d.win, Title: "Import design", Filters: designFileTypes})
	if err != nil {
		if !errors.Is(err, mygo.ErrCanceled) {
			d.projectError = err.Error()
		}
		return
	}
	if len(paths) == 0 {
		return
	}
	d.runProjectDesignOperation(func(p projects.Project) (string, error) { return projects.ImportDesign(p, paths[0]) })
}

func (d *dashboard) selectedProject() *projects.Project {
	if d.projectIndex < 0 || d.projectIndex >= len(d.projects) {
		return nil
	}
	p := d.projects[d.projectIndex]
	return &p
}

func (d *dashboard) runProjectDesignOperation(operation func(projects.Project) (string, error)) {
	if d.projectBusy || d.projectIndex < 0 || d.projectIndex >= len(d.projects) {
		return
	}
	p := d.projects[d.projectIndex]
	d.projectBusy = true
	d.projectError = ""
	go func() {
		defer errreport.Recover()
		path, err := operation(p)
		d.win.Update(func() {
			d.projectBusy = false
			if err != nil {
				d.projectError = err.Error()
				return
			}
			d.openProjectDesign(path)
			if d.projectIndex >= 0 && d.projectIndex < len(d.projects) && d.projects[d.projectIndex].Path == p.Path {
				d.selectProject(d.projectIndex)
			}
		})
	}()
}

// resumeProject brings an open window of the project forward, and
// opens its last design when not.
func (d *dashboard) resumeProject(p projects.Project, lastDesign string) {
	if focusProject(mqt.CanonicalDocumentPath(p.Path)) {
		return
	}
	d.openProjectDesign(lastDesign)
}

func (d *dashboard) openProjectDesign(path string) {
	if _, err := docs.Open(path); err != nil {
		d.projectError = err.Error()
		return
	}
	next := append([]projects.Project(nil), d.projects...)
	for i, p := range next {
		if filepath.Dir(path) == projects.DesignDir(p.Path) {
			next[i].LastDesign = filepath.Base(path)
		}
	}
	if err := projects.RememberDesign(path); err != nil {
		d.projectError = err.Error()
	} else {
		d.projects = next
	}
	addRecent(path)
}

func (d *dashboard) refreshProjectAvailability() {
	if d.win == nil {
		return
	}
	snapshot := append([]projects.Project(nil), d.projects...)
	go func() {
		defer errreport.Recover()
		missing := map[string]bool{}
		for _, p := range snapshot {
			info, err := os.Stat(projects.DesignDir(p.Path))
			missing[p.Path] = err != nil || !info.IsDir()
		}
		d.win.Update(func() { d.projectUnavailable = missing })
	}()
}

// cliUpdateNotice is one muted line, shown only when the installed
// maquette-cli differs from this app's.
func (d *dashboard) cliUpdateNotice(c *ui.Context, colors chromePalette) {
	if !d.cli.needsUpdate() {
		return
	}
	ui.Row(c).FillWidth().Padding(6, 40).Gap(8).AlignItems(ui.Center).Children(func() {
		components.Text(c, "The installed maquette-cli is out of date.").FontSize(12).TextColor(colors.muted)
		components.Button(c, "Update", components.ButtonGhost).FontSize(12).Disabled(d.cli.busy).OnClick(func() { d.cli.install(d.win) })
	})
}
