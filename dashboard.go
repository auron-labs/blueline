package main

// dashboard.go implements FILE-02: the document dashboard. It lists
// autosaved drafts (open, unsaved documents) and recent files with live
// previews, offers list/grid views, sorting and search, and actions per
// document. Recents are kept in our own store so a single entry can be
// removed without touching its file.

import (
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
)

// ---------- recents store ----------

type recentEntry struct {
	Path   string    `json:"path"`
	Opened time.Time `json:"opened"`
}

func recentsPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "penpoc", "recents.json"), nil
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
	if json.Unmarshal(raw, &es) != nil {
		return nil
	}
	return es
}

func saveRecents(es []recentEntry) {
	path, err := recentsPath()
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	raw, _ := json.MarshalIndent(es, "", "  ")
	_ = os.WriteFile(path, raw, 0o600)
}

// addRecent moves path to the front of the recents list.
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

// removeRecent drops one entry; the file itself is never touched.
func removeRecent(path string) {
	var es []recentEntry
	for _, e := range loadRecents() {
		if e.Path != path {
			es = append(es, e)
		}
	}
	saveRecents(es)
}

// ---------- document previews ----------

// renderDocPreview renders d scaled into w×h device pixels, white on
// transparent, via a headless view so it shares the editor's painter.
func renderDocPreview(d *Document, w, h int) *image.RGBA {
	return ui.Render(func(c *ui.Context) {
		ui.Column(c).Grow(1).FillHeight().Background(ui.RGB(255, 255, 255)).Clip().
			Draw(func(p *ui.Painter, r ui.Rect) {
				TextMeasure = canvasMeasurer{p}
				boxes, roots := d.Layout(canvasMeasurer{p})
				var b Rect
				first := true
				for _, e := range roots {
					if bb, ok := boxes[e]; ok {
						if first {
							b = bb
							first = false
						} else {
							b = union(b, bb)
						}
					}
				}
				if first || b.W <= 0 || b.H <= 0 {
					return
				}
				sx := float64(r.W-16) / b.W
				sy := float64(r.H-16) / b.H
				s := sx
				if sy < s {
					s = sy
				}
				if s > 1 {
					s = 1
				}
				tx := r.X + (r.W-float32(b.W*s))/2 - float32(b.X*s)
				ty := r.Y + (r.H-float32(b.H*s))/2 - float32(b.Y*s)
				p.Transform(ui.Scaling(float32(s), float32(s)).Then(ui.Translation(tx, ty)), 0, 0, func() {
					d.Render(p, boxes, roots, canvasMeasurer{p}, NewImageCache())
				})
			})
	}, w, h, 1)
}

// docThumb caches a preview bitmap keyed by file modification time.
type docThumb struct {
	img *ui.Bitmap
	mod time.Time
	doc *Document
}

// ---------- dashboard window ----------

type docCard struct {
	doc     *mygo.Document[*Document] // non-nil: a live open document (draft)
	path    string
	name    string
	opened  time.Time
	mod     time.Time
	edited  bool
	conflict bool
	missing bool
}

type dashboard struct {
	win    *mygo.Window
	grid   bool
	byName bool
	search string
	thumbs map[string]*docThumb
}

var dash *dashboard

// openDashboard shows the dashboard, focusing it if it is already open.
func openDashboard() {
	if dash != nil && !dash.win.IsDestroyed() {
		dash.win.Focus()
		return
	}
	d := &dashboard{grid: true, thumbs: map[string]*docThumb{}}
	dash = d
	d.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     "Penpoc",
		Width:     980,
		Height:    680,
		MinWidth:  720,
		MinHeight: 480,
		Content: ui.View(func(c *ui.Context) {
			d.view(c)
		}),
	})
}

// cards merges live drafts with recent files, newest first.
func (d *dashboard) cards() []docCard {
	var cards []docCard
	openPaths := map[string]bool{}
	var openDocs []*mygo.Document[*Document]
	if docs != nil {
		openDocs = docs.Documents()
	}
	for _, doc := range openDocs {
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
	applyAppearance(c)
	ui.Column(c).Grow(1).FillHeight().Padding(24).Gap(16).Children(func() {
		// header
		ui.Row(c).Gap(10).FillWidth().Children(func() {
			components.Text(c, "PENPOC").Bold()
			ui.Column(c).Grow(1)
			components.TextBox(c, &d.search, components.TextBoxOptions{}).Placeholder("Search documents…").Width(220)
			components.Button(c, "New Document", components.ButtonPrimary).OnClick(func() {
				docs.New()
			})
			components.Button(c, "Open…", components.ButtonSecondary).OnClick(func() {
				if _, err := docs.OpenDialog(); err != nil && err != mygo.ErrCanceled {
					reportError(err)
				}
			})
		})

		// controls row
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
				components.Text(c, "Create a new document or open a .pen file.").Wrap()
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
			card := card
			ui.Column(c).Width(190).Gap(6).Children(func() {
				d.cardBody(c, card, 190, 120)
			})
		}
	})
}

func (d *dashboard) listCards(c *ui.Context, cards []docCard) {
	ui.Column(c).Gap(8).FillWidth().Children(func() {
		for _, card := range cards {
			card := card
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
		if preview.DoubleClicked() {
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

// openCard focuses the live document or opens the file.
func (d *dashboard) openCard(card docCard) {
	if card.doc != nil {
		if w := card.doc.Window(); w != nil {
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

// thumbFor returns a cached preview bitmap for the card.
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
	var doc *Document
	if card.doc != nil {
		doc = card.doc.Content()
	} else {
		f, err := os.Open(card.path)
		if err != nil {
			d.thumbs[key] = &docThumb{mod: mod}
			return nil
		}
		doc, err = Parse(f, filepath.Dir(card.path))
		f.Close()
		if err != nil {
			d.thumbs[key] = &docThumb{mod: mod}
			return nil
		}
	}
	img := renderDocPreview(doc, int(190*2), int(120*2))
	bmp := ui.NewBitmap(img)
	d.thumbs[key] = &docThumb{img: bmp, mod: mod, doc: doc}
	return bmp
}

// reportError surfaces a file error to the user through a dialog.
func reportError(err error) {
	if err != nil {
		mygo.Dialog.Error("Penpoc", err.Error())
	}
}
