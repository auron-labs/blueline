package toolhost

// agent_export.go: an export an agent can read without opening the app. Each
// top-level frame is a PNG, and one manifest lists the layers, note text and
// open comments of every frame.

import (
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"blueline/internal/projects"
	"blueline/internal/session"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const agentManifestName = "manifest.json"

type agentExportLayer struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
	// Metadata is the layer's metadata, by key.
	Metadata map[string]ble.MetadataEntry `json:"metadata,omitempty"`
}

type agentExportNote struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type agentExportFrame struct {
	ID       string             `json:"id"`
	Name     string             `json:"name"`
	Image    string             `json:"image"`
	Width    float64            `json:"width"`
	Height   float64            `json:"height"`
	Layers   []agentExportLayer `json:"layers"`
	Notes    []agentExportNote  `json:"notes"`
	Comments []map[string]any   `json:"comments"`
}

type agentManifest struct {
	Design string             `json:"design"`
	Scale  float64            `json:"scale"`
	Frames []agentExportFrame `json:"frames"`
	// Comments are the open comments that belong to no frame: attached to a
	// removed layer, to nothing, or to a canvas point outside every frame.
	Comments []map[string]any `json:"comments"`
	// Credits are the found pictures the frames show, once each.
	Credits []ble.PictureCredit `json:"credits,omitempty"`
}

func hundredths(v float64) float64 { return math.Round(v*100) / 100 }

func frameOf(e *ble.Expanded) *ble.Expanded {
	for e.Parent != nil {
		e = e.Parent
	}
	return e
}

// exportForAgents writes each top-level frame of design as a PNG and the manifest into
// dir, and returns the manifest.
func exportForAgents(s *session.Session, design, dir string, scale float64) (*agentManifest, error) {
	frames := s.Slides()
	if len(frames) == 0 {
		return nil, errors.New("no top-level frames to export")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // G301: an export folder in the person's project gets ordinary permissions
		return nil, fmt.Errorf("create export folder: %w", err)
	}
	m := &agentManifest{Design: filepath.Base(design), Scale: scale, Frames: []agentExportFrame{}, Comments: []map[string]any{}}
	frameAt := map[*ble.Expanded]int{}
	taken := map[string]bool{}
	for i, e := range frames {
		image := session.UniqueFileName(fmt.Sprintf("%02d-%s", i+1, e.Name()), ".png", taken)
		data, err := s.LayerBytes(e, "png", scale)
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(dir, image), data, 0o644); err != nil { //nolint:gosec // G306: exported images in the person's project get ordinary permissions
			return nil, fmt.Errorf("write frame image: %w", err)
		}
		b := s.Layout().Boxes[e]
		f := agentExportFrame{
			ID: e.Node.ID, Name: e.Name(), Image: image, Width: hundredths(b.W), Height: hundredths(b.H),
			Layers: []agentExportLayer{}, Notes: []agentExportNote{}, Comments: []map[string]any{},
		}
		var walk func(l *ble.Expanded)
		walk = func(l *ble.Expanded) {
			id := s.AnchorID(l)
			f.Layers = append(f.Layers, agentExportLayer{ID: id, Name: l.Name(), Type: l.Node.Type, Metadata: s.Doc.LayerMetadata(l.Node.ID)})
			if credit, ok := l.Node.PictureCredit(); ok && !slices.Contains(m.Credits, credit) {
				m.Credits = append(m.Credits, credit)
			}
			if l.Node.Type == "note" {
				f.Notes = append(f.Notes, agentExportNote{ID: id, Text: l.Node.Str("content")})
			}
			for _, k := range l.Children {
				walk(k)
			}
		}
		walk(e)
		m.Frames = append(m.Frames, f)
		frameAt[e] = len(m.Frames) - 1
	}
	for _, c := range s.Doc.Comments() {
		if c.Resolved {
			continue
		}
		info := s.CommentInfo(c)
		if f := commentFrame(s, c, frames); f != nil {
			m.Frames[frameAt[f]].Comments = append(m.Frames[frameAt[f]].Comments, info)
		} else {
			m.Comments = append(m.Comments, info)
		}
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode manifest: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, agentManifestName), append(raw, '\n'), 0o644); err != nil { //nolint:gosec // G306: the manifest in the person's project gets ordinary permissions
		return nil, fmt.Errorf("write manifest: %w", err)
	}
	return m, nil
}

// commentFrame is the exported frame a comment belongs to: the one holding its
// layer, or containing its canvas point.
func commentFrame(s *session.Session, c ble.Comment, frames []*ble.Expanded) *ble.Expanded {
	if c.NodeID != "" {
		if e := s.CommentLayer(c.NodeID); e != nil {
			return frameOf(e)
		}
		return nil
	}
	if c.Point == nil {
		return nil
	}
	for _, f := range frames {
		b := s.Layout().Boxes[f]
		if c.Point.X >= b.X && c.Point.X <= b.X+b.W && c.Point.Y >= b.Y && c.Point.Y <= b.Y+b.H {
			return f
		}
	}
	return nil
}

// ExportForAgents exports design into dir, or the default folder beside the
// design when dir is empty, and returns the manifest's path.
func ExportForAgents(s *session.Session, design, dir string, scale float64) (string, error) {
	if dir == "" {
		dir = defaultAgentExportDir(design)
	}
	if _, err := exportForAgents(s, design, dir, scale); err != nil {
		return "", err
	}
	return filepath.Join(dir, agentManifestName), nil
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// ExportProjectForAgents exports every design with screens in the project
// holding path into <dir>/<folder>/<slugified design name>/, dir being
// blueline-export in the project when empty, and returns dir.
func ExportProjectForAgents(path, dir string, scale float64) (string, error) {
	if scale <= 0 {
		return "", fmt.Errorf("invalid scale %v", scale)
	}
	root, ok := projects.RootOf(path)
	if !ok {
		return "", fmt.Errorf("%s is not inside a project's %s folder", path, docpath.DesignDirName)
	}
	designs, err := projects.DiscoverDesigns(projects.Project{Path: root})
	if err != nil {
		return "", err
	}
	if dir == "" {
		dir = filepath.Join(root, "blueline-export")
	}
	for _, d := range designs {
		if d.Err != nil {
			return "", fmt.Errorf("%s: %w", d.Path, d.Err)
		}
		if d.System || d.Screens == 0 {
			continue
		}
		s, err := LoadSession(d.Path)
		if err != nil {
			return "", err
		}
		name := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(d.Name), "-"), "-")
		if name == "" {
			name = "design"
		}
		if _, err := ExportForAgents(s, d.Path, filepath.Join(dir, filepath.FromSlash(d.Folder), name), scale); err != nil {
			return "", fmt.Errorf("%s: %w", d.Path, err)
		}
	}
	return dir, nil
}

func defaultAgentExportDir(designPath string) string {
	return strings.TrimSuffix(designPath, filepath.Ext(designPath)) + "-export"
}

// allowsFolder reports whether dir lies inside the turn's scope: its project,
// or the folder of the design it was started from.
func (t *agentTurn) allowsFolder(dir string) bool {
	root := filepath.Dir(t.design)
	if t.project != nil {
		root = t.project.Path
	}
	rel, err := filepath.Rel(docpath.Canonical(root), docpath.Canonical(dir))
	return err == nil && filepath.IsLocal(rel)
}

func (c *toolCall) exportForAgents() (any, error) {
	const required = "export_for_agents: filePath required"
	p, err := decode[struct {
		FilePath string `json:"filePath"`
		OutDir   string `json:"outDir"`
	}](c, fixedError(required))
	if err != nil || p.FilePath == "" {
		return nil, errors.New(required)
	}
	dir := p.OutDir
	switch {
	case dir == "":
		dir = defaultAgentExportDir(p.FilePath)
	case !filepath.IsAbs(dir):
		return nil, errors.New("export_for_agents: outDir must be an absolute path")
	}
	if c.turn != nil && !c.turn.allowsFolder(dir) {
		return nil, fmt.Errorf("export_for_agents: %s is outside this agent's scope: write inside %s", dir, c.turn.scopeName())
	}
	var s *session.Session
	c.env.OnMain(func() { s, err = c.pickOrOpen(c.turn, p.FilePath) })
	if err != nil {
		return nil, err
	}
	c.loadRemoteAssets(s)
	var m *agentManifest
	c.env.OnMain(func() { m, err = exportForAgents(s, p.FilePath, dir, defaultScreenshotScale) })
	if err != nil {
		return nil, fmt.Errorf("export_for_agents: %w", err)
	}
	images := make([]string, len(m.Frames))
	for i, f := range m.Frames {
		images[i] = filepath.Join(dir, f.Image)
	}
	return map[string]any{"ok": true, "filePath": p.FilePath, "outDir": dir, "manifest": filepath.Join(dir, agentManifestName), "images": images}, nil
}
