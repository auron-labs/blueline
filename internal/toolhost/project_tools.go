package toolhost

// project_tools.go implements the project tools: list, create, open
// and rename the designs in a project's .blueline folder. A design is always
// opened in the editor before it is touched, so the user sees every change
// and can undo it; the tool host keeps no copy of its own.

import (
	"blueline/internal/ble"
	"blueline/internal/libraries/looks"
	"blueline/internal/projects"
	"blueline/internal/session"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// project is the project a tool acts on: the Agent panel turn's project. For
// other clients it is the registered project at root, the folder the client was
// started in, else the active one.
func (h *Host) project(turn *agentTurn, root string) (projects.Project, error) {
	if turn != nil {
		if turn.project == nil {
			return projects.Project{}, errors.New("this design is outside a Blueline project")
		}
		return *turn.project, nil
	}
	if root != "" {
		if registered, err := h.env.RegisteredProjects(); err == nil {
			want := ble.CanonicalDocumentPath(root)
			for _, p := range registered {
				if ble.CanonicalDocumentPath(p.Path) == want {
					return p, nil
				}
			}
		}
	}
	if p := h.env.ActiveProject(); p != nil {
		return *p, nil
	}
	return projects.Project{}, errors.New("no Blueline project is active: focus a design in the project, or select the project on the dashboard")
}

func (h *Host) sessionKey(path string) string {
	want := ble.CanonicalDocumentPath(path)
	for key := range h.sessions {
		if ble.CanonicalDocumentPath(key) == want {
			return key
		}
	}
	return ""
}

func (c *toolCall) listDesigns() (any, error) {
	project, err := c.project(c.turn, c.root)
	if err != nil {
		return nil, err
	}
	found, err := projects.DiscoverDesigns(project)
	if err != nil {
		return nil, err
	}
	systems := map[string]string{} // canonical file → name
	for _, d := range found {
		if d.System {
			systems[ble.CanonicalDocumentPath(d.Path)] = d.Name
		}
	}
	designs, designSystems := []map[string]any{}, []map[string]any{}
	for _, d := range found {
		entry := map[string]any{"name": d.Name, "filePath": d.Path, "open": c.sessionKey(d.Path) != ""}
		if d.Folder != "" {
			entry["folder"] = d.Folder
		}
		if d.Err != nil {
			entry["error"] = d.Err.Error()
		}
		if d.System {
			designSystems = append(designSystems, entry)
			continue
		}
		entry["screens"] = d.Screens
		if len(d.Metadata) > 0 {
			entry["metadata"] = d.Metadata
		}
		if name := systems[ble.CanonicalDocumentPath(d.Uses)]; name != "" {
			entry["designSystem"] = name
		}
		designs = append(designs, entry)
	}
	return map[string]any{
		"project":       map[string]any{"name": project.Name, "path": project.Path},
		"designs":       designs,
		"designSystems": designSystems,
	}, nil
}

// availableDesignSystems lists the design systems of the tool's project, for
// a design not attached to one. Without a project there are none to offer.
func (h *Host) availableDesignSystems(turn *agentTurn, root string) []map[string]any {
	project, err := h.project(turn, root)
	if err != nil {
		return nil
	}
	found, err := projects.DiscoverDesigns(project)
	if err != nil {
		return nil
	}
	var systems []map[string]any
	for _, d := range found {
		if d.System && d.Err == nil {
			systems = append(systems, map[string]any{"name": d.Name, "filePath": d.Path})
		}
	}
	return systems
}

// createDesign adds a design to the project and opens it, so that the caller
// can edit it and the user can see and undo the edits.
func (c *toolCall) createDesign() (any, error) {
	const required = "create_design: name required"
	p, err := decode[struct {
		Name         string `json:"name"`
		DesignSystem string `json:"designSystem"`
	}](c, fixedError(required))
	if err != nil || strings.TrimSpace(p.Name) == "" {
		return nil, errors.New(required)
	}
	project, err := c.project(c.turn, c.root)
	if err != nil {
		return nil, fmt.Errorf("create_design: %w", err)
	}
	name := strings.TrimSpace(p.Name)
	var path string
	if p.DesignSystem == "" {
		path, err = projects.CreateNamedDesign(project, name)
	} else {
		path, err = createDesignUsingSystem(project, name, p.DesignSystem)
	}
	if err != nil {
		return nil, err
	}
	opened, err := c.env.OpenDesign(path)
	if err != nil {
		return nil, fmt.Errorf("created %s but could not open it: %w", path, err)
	}
	return map[string]any{"ok": true, "filePath": opened}, nil
}

// createDesignSystem adds a design system to the project, empty or copied
// from a starter look, and opens it. Unlike create_design it refuses a taken
// name: designs attach a system by name, so a numbered copy would be
// ambiguous.
func (c *toolCall) createDesignSystem() (any, error) {
	p, err := decode[struct {
		Title string `json:"title"`
		From  string `json:"from"`
	}](c, invalidPayload("create_design_system"))
	if err != nil {
		return nil, err
	}
	var look looks.Look
	if p.From != "" {
		var ok bool
		if look, ok = looks.Lookup(p.From); !ok {
			names := make([]string, len(looks.All))
			for i, l := range looks.All {
				names[i] = l.Name
			}
			return nil, fmt.Errorf("create_design_system: there is no starter look named %q; the looks are %s", p.From, strings.Join(names, ", "))
		}
	}
	title := strings.TrimSpace(p.Title)
	if title == "" || title == "." || title == ".." || strings.ContainsAny(title, `/\`) {
		return nil, fmt.Errorf("create_design_system: %q is not a valid design system name", p.Title)
	}
	project, err := c.project(c.turn, c.root)
	if err != nil {
		return nil, fmt.Errorf("create_design_system: %w", err)
	}
	found, err := projects.DiscoverDesigns(project)
	if err != nil {
		return nil, err
	}
	for _, d := range found {
		if strings.EqualFold(filepath.Base(d.Path), title+".lib.ble") || (d.System && strings.EqualFold(d.Name, title)) {
			return nil, fmt.Errorf("create_design_system: the project already has a design system named %q (%s)", d.Name, d.RelPath())
		}
	}
	var from *ble.Document
	if p.From != "" {
		from = look.Document()
	}
	path, err := projects.CreateProjectDesignSystem(project, title, from)
	if err != nil {
		return nil, fmt.Errorf("create_design_system: %w", err)
	}
	opened, err := c.env.OpenDesign(path)
	if err != nil {
		return nil, fmt.Errorf("created %s but could not open it: %w", path, err)
	}
	return map[string]any{"ok": true, "filePath": opened, "designSystem": title}, nil
}

// findProjectSystem returns the file of the project's design system that
// system names: its name, file name without extension, file name, path inside
// .blueline or full path.
func findProjectSystem(project projects.Project, system string) (string, error) {
	designs, err := projects.DiscoverDesigns(project)
	if err != nil {
		return "", err
	}
	var available, matches, matched []string
	for _, design := range designs {
		if !design.System || design.Err != nil {
			continue
		}
		if strings.EqualFold(system, design.RelPath()) || system != "" && ble.CanonicalDocumentPath(system) == ble.CanonicalDocumentPath(design.Path) {
			return design.Path, nil
		}
		base := strings.TrimSuffix(filepath.Base(design.Path), ".ble")
		base = strings.TrimSuffix(base, ".lib")
		if strings.EqualFold(system, design.Name) || strings.EqualFold(system, base) || strings.EqualFold(system, filepath.Base(design.Path)) {
			matches, matched = append(matches, design.Path), append(matched, design.RelPath())
		}
		available = append(available, design.Name)
	}
	switch len(matches) {
	case 0:
		return "", fmt.Errorf("design system %q not found in this project; available: %s", system, strings.Join(available, ", "))
	case 1:
		return matches[0], nil
	}
	return "", fmt.Errorf("several design systems are named %q; pass the filePath of one of %s", system, strings.Join(matched, ", "))
}

func createDesignUsingSystem(project projects.Project, name, system string) (string, error) {
	path, err := findProjectSystem(project, system)
	if err != nil {
		return "", err
	}
	source, err := ble.ReadDesignSystem(path)
	if err != nil {
		return "", err
	}
	return projects.CreateNamedDesignUsingSystem(project, name, path, projects.DefaultModes(source))
}

// projectDesignFile checks that path is a .ble file in a registered project's
// .blueline folder and returns that project.
func (h *Host) projectDesignFile(path string) (projects.Project, error) {
	if path == "" {
		return projects.Project{}, errors.New("filePath required")
	}
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Ext(path), ".ble") {
		return projects.Project{}, fmt.Errorf("%q is not the absolute path of a .ble design", path)
	}
	registered, err := h.env.RegisteredProjects()
	if err != nil {
		return projects.Project{}, err
	}
	project := projects.ForDocument(registered, path)
	if project == nil {
		return projects.Project{}, fmt.Errorf("%s is not in a Blueline project's .blueline folder", path)
	}
	if _, err := os.Stat(path); err != nil {
		return projects.Project{}, fmt.Errorf("find design: %w", err)
	}
	return *project, nil
}

// openProjectFile opens a project design in the editor, or focuses it when it
// is open, and returns the path its session is registered under.
func (h *Host) openProjectFile(path string) (string, error) {
	if _, err := h.projectDesignFile(path); err != nil {
		return "", err
	}
	return h.env.OpenDesign(path)
}

func (c *toolCall) openDesignTool() (any, error) {
	p, err := decode[struct {
		FilePath string `json:"filePath"`
	}](c, invalidPayload("open_design"))
	if err != nil {
		return nil, err
	}
	opened, err := c.openProjectFile(p.FilePath)
	if err != nil {
		return nil, fmt.Errorf("open_design: %w", err)
	}
	return map[string]any{"ok": true, "filePath": opened}, nil
}

// pickOrOpen is pick for tools that edit a design: a project design that is
// not open yet is opened in the editor first.
func (h *Host) pickOrOpen(turn *agentTurn, filePath string) (*session.Session, error) {
	s, err := h.pick(turn, filePath)
	if err == nil || filePath == "" {
		return s, err
	}
	if _, ok := h.sessions[filePath]; ok {
		return s, err
	}
	opened, openErr := h.openProjectFile(filePath)
	if openErr != nil {
		return nil, fmt.Errorf("%w (and it could not be opened: %w)", err, openErr)
	}
	return h.pick(turn, opened)
}

func (c *toolCall) renameDesignTool() (any, error) {
	p, err := decode[struct {
		FilePath string `json:"filePath"`
		Name     string `json:"name"`
	}](c, invalidPayload("rename_design"))
	if err != nil {
		return nil, err
	}
	project, err := c.projectDesignFile(p.FilePath)
	if err != nil {
		return nil, fmt.Errorf("rename_design: %w", err)
	}
	name := strings.TrimSuffix(strings.TrimSpace(p.Name), ".ble")
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) || strings.HasSuffix(name, ".lib") {
		return nil, fmt.Errorf("rename_design: %q is not a valid design name", p.Name)
	}
	found, err := projects.DiscoverDesigns(project)
	if err != nil {
		return nil, err
	}
	for _, d := range found {
		if ble.CanonicalDocumentPath(d.Path) != ble.CanonicalDocumentPath(p.FilePath) {
			continue
		}
		if d.System {
			return nil, errors.New("rename_design: design systems cannot be renamed; designs attached to one import it by file name")
		}
		target := filepath.Join(filepath.Dir(p.FilePath), name+".ble")
		if target == p.FilePath {
			return map[string]any{"ok": true, "filePath": p.FilePath}, nil
		}
		if _, err := os.Lstat(target); err == nil {
			return nil, fmt.Errorf("rename_design: %s already exists", filepath.Base(target))
		}
		renamed, err := c.env.RenameDesign(p.FilePath, target)
		if err != nil {
			return nil, fmt.Errorf("rename_design: %w", err)
		}
		c.followRename(p.FilePath, renamed)
		return map[string]any{"ok": true, "filePath": renamed, "previousFilePath": p.FilePath}, nil
	}
	return nil, fmt.Errorf("rename_design: %s is not a design in project %s", p.FilePath, project.Name)
}

// followRename moves the design's tool registration and turn bookkeeping to
// its new path now; the editor's own registration follows asynchronously.
func (h *Host) followRename(from, to string) {
	key := h.sessionKey(from)
	if s := h.sessions[key]; s != nil {
		h.RegisterSession(key, to, s)
	}
	for _, turn := range h.turns {
		for _, change := range turn.changes {
			if change.Path == key || change.Path == from {
				change.Path = to
			}
		}
	}
}
