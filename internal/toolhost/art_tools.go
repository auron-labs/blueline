package toolhost

// art_tools.go implements the artwork tools: create an art file, import SVG
// into a design or art file, place an artboard in a design and write one layer
// as SVG.

import (
	"blueline/internal/atomicfile"
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"blueline/internal/projects"
	"blueline/internal/session"
	"blueline/internal/svgimport"
	"blueline/internal/textfmt"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// maxSVGFile is the largest SVG file import_svg reads.
const maxSVGFile = svgimport.MaxBytes

// canvasGap separates a new top-level layer from what is already there.
const canvasGap = 80

func (c *toolCall) createArt() (any, error) {
	const required = "create_art: name required"
	p, err := decode[struct {
		Name         string `json:"name"`
		DesignSystem string `json:"designSystem"`
	}](c, fixedError(required))
	name := strings.TrimSpace(p.Name)
	if err != nil || name == "" {
		return nil, errors.New(required)
	}
	if !docpath.IsName(name) {
		return nil, fmt.Errorf("create_art: %q is not a valid name", p.Name)
	}
	project, err := c.project(c.turn, c.root)
	if err != nil {
		return nil, fmt.Errorf("create_art: %w", err)
	}
	system := ""
	if p.DesignSystem != "" {
		if system, err = findProjectSystem(project, p.DesignSystem); err != nil {
			return nil, fmt.Errorf("create_art: %w", err)
		}
	}
	path, err := projects.CreateArt(project, "", name, system)
	if err != nil {
		return nil, fmt.Errorf("create_art: %w", err)
	}
	opened, err := c.env.OpenDesign(path)
	if err != nil {
		return nil, fmt.Errorf("created %s but could not open it: %w", path, err)
	}
	s, err := c.pick(c.turn, opened)
	if err != nil {
		return nil, fmt.Errorf("create_art: %w", err)
	}
	return map[string]any{"ok": true, "filePath": opened, "artboardId": s.Doc.Artboards()[0].ID}, nil
}

func (c *toolCall) importSVG() (any, error) {
	const required = "import_svg: filePath and one of svg or svgFile required"
	p, err := decode[struct {
		FilePath string   `json:"filePath"`
		SVG      string   `json:"svg"`
		SVGFile  string   `json:"svgFile"`
		Name     string   `json:"name"`
		ParentID string   `json:"parentId"`
		X        *float64 `json:"x"`
		Y        *float64 `json:"y"`
	}](c, invalidPayload("import_svg"))
	if err != nil {
		return nil, err
	}
	if p.FilePath == "" || (p.SVG == "") == (p.SVGFile == "") {
		return nil, errors.New(required)
	}
	markup, name := []byte(p.SVG), strings.TrimSpace(p.Name)
	if p.SVGFile != "" {
		if markup, err = c.readSVGFile(p.SVGFile); err != nil {
			return nil, fmt.Errorf("import_svg: %w", err)
		}
		if name == "" {
			name = strings.TrimSuffix(filepath.Base(p.SVGFile), filepath.Ext(p.SVGFile))
		}
	}
	if name == "" {
		name = "SVG"
	}
	s, err := c.pickOrOpen(c.turn, p.FilePath)
	if err != nil {
		return nil, fmt.Errorf("import_svg: %w", err)
	}
	if err := checkParent(s, p.ParentID); err != nil {
		return nil, fmt.Errorf("import_svg: %w", err)
	}
	res, err := svgimport.Import(markup, name, s.Doc.IDAllocator())
	if err != nil {
		return nil, fmt.Errorf("import_svg: %w", err)
	}
	x, y := placement(s, p.ParentID, p.X, p.Y)
	res.Root.Set("x", x)
	res.Root.Set("y", y)
	return c.edit(p.FilePath, s, func() (any, error) {
		if err := s.WS.Edit("Import SVG", func(d *ble.Document) error {
			d.AddChild(d.FindLocal(p.ParentID), res.Root)
			return nil
		}); err != nil {
			return nil, fmt.Errorf("import_svg: %w", err)
		}
		return map[string]any{
			"ok": true, "filePath": p.FilePath, "nodeId": res.Root.ID,
			"width": res.Root.Value("width"), "height": res.Root.Value("height"),
			"unsupported": append([]string{}, res.Unsupported...),
		}, nil
	})
}

// readSVGFile reads the file an import_svg call names. An agent turn may only
// read inside its own scope.
func (c *toolCall) readSVGFile(path string) ([]byte, error) {
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Ext(path), ".svg") {
		return nil, fmt.Errorf("svgFile %q must be the absolute path of a .svg file", path)
	}
	// Cleaned first, so the file opened is the one the scope check saw: ".."
	// after a symlink would otherwise lead elsewhere.
	path = filepath.Clean(path)
	if c.turn != nil && !c.turn.allowsFolder(path) {
		return nil, fmt.Errorf("%s is outside this agent's scope: read from inside %s", path, c.turn.scopeName())
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("read svgFile: %w", err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxSVGFile+1))
	if err != nil {
		return nil, fmt.Errorf("read svgFile: %w", err)
	}
	if len(data) > maxSVGFile {
		return nil, fmt.Errorf("svgFile %s is larger than %d MB", path, maxSVGFile>>20)
	}
	return data, nil
}

// checkParent reports why new layers cannot go under parentID, which is "" for
// the top level.
func checkParent(s *session.Session, parentID string) error {
	if parentID == "" {
		return nil
	}
	n := s.Doc.FindLocal(parentID)
	if n == nil {
		return fmt.Errorf("no node %q to use as parentId", parentID)
	}
	if n.Type != "frame" && n.Type != "group" {
		return fmt.Errorf("parentId %q is a %s; use a frame or group", parentID, n.Type)
	}
	return nil
}

// placement is where a new layer goes: where the call says, else the corner of
// its parent, or at the top level to the right of what is there.
func placement(s *session.Session, parentID string, x, y *float64) (float64, float64) {
	var atX, atY float64
	if parentID == "" {
		boxes := make([]ble.Rect, 0, len(s.Layout().Roots))
		laid := s.Layout()
		for _, root := range laid.Roots {
			boxes = append(boxes, laid.Boxes.At(root))
		}
		if all, ok := ble.UnionAll(boxes...); ok {
			atX, atY = ble.RoundTo(all.X+all.W+canvasGap, 3), ble.RoundTo(all.Y, 3)
		}
	}
	if x != nil {
		atX = *x
	}
	if y != nil {
		atY = *y
	}
	return atX, atY
}

// findProjectArt returns the project's art file that art names: its name, file
// name, path inside .blueline or full path.
func findProjectArt(project projects.Project, art string) (projects.Design, error) {
	designs, err := projects.DiscoverDesigns(project)
	if err != nil {
		return projects.Design{}, err
	}
	var available, matched []string
	var matches []projects.Design
	for _, d := range designs {
		if !d.Art || d.Err != nil {
			continue
		}
		if strings.EqualFold(art, d.RelPath()) || art != "" && docpath.Canonical(art) == docpath.Canonical(d.Path) {
			return d, nil
		}
		if strings.EqualFold(art, d.Name) || strings.EqualFold(art, filepath.Base(d.Path)) {
			matches, matched = append(matches, d), append(matched, d.RelPath())
		}
		available = append(available, d.Name)
	}
	switch len(matches) {
	case 0:
		return projects.Design{}, fmt.Errorf("art file %q not found in this project; available: %s", art, strings.Join(available, ", "))
	case 1:
		return matches[0], nil
	}
	return projects.Design{}, fmt.Errorf("several art files are named %q; pass the filePath of one of %s", art, strings.Join(matched, ", "))
}

// findArtboard returns the id of the artboard of art that name names, by id or
// by a name only one artboard has. It reads what the file holds now, unsaved
// changes included.
func findArtboard(art projects.Design, name string) (string, error) {
	doc, err := ble.ReadArt(art.Path)
	if err != nil {
		return "", err
	}
	var named, available []string
	for _, board := range doc.Artboards() {
		if board.ID == name {
			return board.ID, nil
		}
		if strings.EqualFold(board.Str("name"), name) {
			named = append(named, board.ID)
		}
		available = append(available, fmt.Sprintf("%s (%s)", board.ID, board.Str("name")))
	}
	if len(named) == 1 {
		return named[0], nil
	}
	return "", fmt.Errorf("%s has no single artboard %q; pass an id: %s", art.Name, name, strings.Join(available, ", "))
}

func (c *toolCall) placeArt() (any, error) {
	const required = "place_art: filePath, art and artboard required"
	p, err := decode[struct {
		FilePath string   `json:"filePath"`
		Art      string   `json:"art"`
		Artboard string   `json:"artboard"`
		ParentID string   `json:"parentId"`
		X        *float64 `json:"x"`
		Y        *float64 `json:"y"`
		Width    float64  `json:"width"`
		Height   float64  `json:"height"`
	}](c, invalidPayload("place_art"))
	if err != nil {
		return nil, err
	}
	if p.FilePath == "" || p.Art == "" || p.Artboard == "" {
		return nil, errors.New(required)
	}
	if p.Width < 0 || p.Height < 0 {
		return nil, errors.New("place_art: width and height must be positive")
	}
	project, err := c.project(c.turn, c.root)
	if err != nil {
		return nil, fmt.Errorf("place_art: %w", err)
	}
	art, err := findProjectArt(project, p.Art)
	if err != nil {
		return nil, fmt.Errorf("place_art: %w", err)
	}
	artboard, err := findArtboard(art, p.Artboard)
	if err != nil {
		return nil, fmt.Errorf("place_art: %w", err)
	}
	s, err := c.pickOrOpen(c.turn, p.FilePath)
	if err != nil {
		return nil, fmt.Errorf("place_art: %w", err)
	}
	if err := checkParent(s, p.ParentID); err != nil {
		return nil, fmt.Errorf("place_art: %w", err)
	}
	x, y := placement(s, p.ParentID, p.X, p.Y)
	return c.edit(p.FilePath, s, func() (any, error) {
		inst, alias, err := s.WS.PlaceArt(p.FilePath, art.Path, artboard, s.Doc.FindLocal(p.ParentID), x, y, p.Width, p.Height)
		if err != nil {
			return nil, fmt.Errorf("place_art: %w", err)
		}
		out := map[string]any{"ok": true, "filePath": p.FilePath, "nodeId": inst.ID, "alias": alias}
		if box := layoutBounds(s.Layout(), inst.ID); box != nil {
			out["bounds"] = box
		}
		if key := c.sessionKey(art.Path); key != "" && c.sessions[key].WS.Dirty {
			out["note"] = filepath.Base(art.Path) + " has unsaved changes; save it too, or this design may not open"
		}
		return out, nil
	})
}

func (c *toolCall) exportSVG() (any, error) {
	const required = "export_svg: filePath, nodeId and outPath required"
	p, err := decode[struct {
		FilePath string `json:"filePath"`
		NodeID   string `json:"nodeId"`
		OutPath  string `json:"outPath"`
	}](c, fixedError(required))
	if err != nil || p.FilePath == "" || p.NodeID == "" || p.OutPath == "" {
		return nil, errors.New(required)
	}
	if !filepath.IsAbs(p.OutPath) || !strings.EqualFold(filepath.Ext(p.OutPath), ".svg") {
		return nil, errors.New("export_svg: outPath must be the absolute path of a .svg file")
	}
	p.OutPath = filepath.Clean(p.OutPath)
	if c.turn != nil && !c.turn.allowsFolder(p.OutPath) {
		return nil, fmt.Errorf("export_svg: %s is outside this agent's scope: write inside %s", p.OutPath, c.turn.scopeName())
	}
	var s *session.Session
	c.env.OnMain(func() { s, err = c.pickOrOpen(c.turn, p.FilePath) })
	if err != nil {
		return nil, err
	}
	c.loadRemoteAssets(s)
	var data []byte
	c.env.OnMain(func() { data, err = s.NodeSVG(p.NodeID) })
	if err != nil {
		return nil, fmt.Errorf("export_svg: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(p.OutPath), 0o755); err != nil { //nolint:gosec // G301: an export folder in the person's project gets ordinary permissions
		return nil, fmt.Errorf("export_svg: %w", err)
	}
	if err := atomicfile.WriteFile(p.OutPath, data, 0o644); err != nil {
		return nil, fmt.Errorf("export_svg: %w", err)
	}
	return map[string]any{"ok": true, "filePath": p.FilePath, "nodeId": p.NodeID, "outPath": p.OutPath}, nil
}

// withArtboardWarnings adds to an execute call's result the designs left
// placing an artboard that the snippet removed from an art file: they will not
// open once the file is saved. had is the artboards before it ran.
func (c *toolCall) withArtboardWarnings(result any, s *session.Session, had []*ble.Node) any {
	var removed []string
	for _, board := range had {
		if n := s.Doc.FindLocal(board.ID); n == nil || !n.Artboard() {
			removed = append(removed, board.ID)
		}
	}
	if removed == nil {
		return result
	}
	consumers, err := c.SystemConsumers(c.filePath)
	if err != nil {
		slog.Warn("find designs placing a removed artboard", "path", c.filePath, "error", err)
		return result
	}
	var warnings []string
	for _, consumer := range consumers {
		var placed []string
		consumer.doc.EachNode(func(n *ble.Node) bool {
			for _, alias := range consumer.aliases {
				for _, id := range removed {
					if n.Type == "ref" && n.RefID() == alias+":"+id && !slices.Contains(placed, id) {
						placed = append(placed, id)
					}
				}
			}
			return true
		})
		if placed != nil {
			warnings = append(warnings, fmt.Sprintf("%s places removed artboard %s and will not open once this file is saved; remove those instances, or undo the removal", projects.ShortPath(consumer.path), textfmt.List(placed)))
		}
	}
	if warnings == nil {
		return result
	}
	if m, ok := result.(map[string]any); ok {
		m["warnings"] = warnings
		return m
	}
	return map[string]any{"result": result, "warnings": warnings}
}
