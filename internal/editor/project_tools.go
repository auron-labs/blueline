package editor

// project_tools.go implements the project tools: list, create, open
// and rename the designs in a project's .pen folder. A design is always
// opened in the editor before it is touched, so the user sees every change
// and can undo it; the tool host keeps no copy of its own.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"

	"penpoc/internal/pen"
	"penpoc/internal/projects"
)

// project is the project a tool acts on: the Agent panel turn's project, or
// for other clients the active one (see activeProject).
func (h *toolHost) project(turn *agentTurn) (projects.Project, error) {
	if turn != nil {
		if turn.project == nil {
			return projects.Project{}, errors.New("this design is outside a Penpoc project")
		}
		return *turn.project, nil
	}
	if h.activeProject != nil {
		if p := h.activeProject(); p != nil {
			return *p, nil
		}
	}
	return projects.Project{}, errors.New("no Penpoc project is active: focus a design in the project, or select the project on the dashboard")
}

// focusedProject is the project of the focused editor window's design, else
// the project selected on the dashboard.
func focusedProject() *projects.Project {
	registered, err := projects.Load()
	if err != nil {
		return nil
	}
	if docs != nil {
		if doc := docs.ForWindow(mygo.FocusedWindow()); doc != nil {
			if p := projectForDocument(registered, doc.Path()); p != nil {
				return p
			}
		}
	}
	if i := projects.LoadSelected(registered); i >= 0 {
		return &registered[i]
	}
	return nil
}

// sessionKey is the path an open design's session is registered under.
func (h *toolHost) sessionKey(path string) string {
	want := canonicalDocumentPath(path)
	for key := range h.sessions {
		if canonicalDocumentPath(key) == want {
			return key
		}
	}
	return ""
}

func (h *toolHost) listDesigns(turn *agentTurn) (any, error) {
	project, err := h.project(turn)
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
			systems[canonicalDocumentPath(d.Path)] = d.Name
		}
	}
	designs, designSystems := []map[string]any{}, []map[string]any{}
	for _, d := range found {
		entry := map[string]any{"name": d.Name, "filePath": d.Path, "open": h.sessionKey(d.Path) != ""}
		if d.Err != nil {
			entry["error"] = d.Err.Error()
		}
		if d.System {
			designSystems = append(designSystems, entry)
			continue
		}
		entry["screens"] = d.Screens
		if name := systems[canonicalDocumentPath(d.Uses)]; name != "" {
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
func (h *toolHost) availableDesignSystems(turn *agentTurn) []map[string]any {
	project, err := h.project(turn)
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
func (h *toolHost) createDesign(turn *agentTurn, payload json.RawMessage) (any, error) {
	var p struct {
		Name         string `json:"name"`
		DesignSystem string `json:"designSystem"`
	}
	if err := json.Unmarshal(payload, &p); err != nil || strings.TrimSpace(p.Name) == "" {
		return nil, errors.New("create_design: name required")
	}
	if h.openDesign == nil {
		return nil, errors.New("create_design needs the Penpoc editor")
	}
	project, err := h.project(turn)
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
	opened, err := h.openDesign(path)
	if err != nil {
		return nil, fmt.Errorf("created %s but could not open it: %w", path, err)
	}
	return map[string]any{"ok": true, "filePath": opened}, nil
}

// createDesignSystem adds an empty design system to the project and opens it.
// Unlike create_design it refuses a taken name: designs attach a system by
// name, so a numbered copy would be ambiguous.
func (h *toolHost) createDesignSystem(turn *agentTurn, payload json.RawMessage) (any, error) {
	var p struct {
		Title string `json:"title"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, fmt.Errorf("create_design_system: invalid payload: %w", err)
	}
	title := strings.TrimSpace(p.Title)
	if title == "" || title == "." || title == ".." || strings.ContainsAny(title, `/\`) {
		return nil, fmt.Errorf("create_design_system: %q is not a valid design system name", p.Title)
	}
	if h.openDesign == nil {
		return nil, errors.New("create_design_system needs the Penpoc editor")
	}
	project, err := h.project(turn)
	if err != nil {
		return nil, fmt.Errorf("create_design_system: %w", err)
	}
	found, err := projects.DiscoverDesigns(project)
	if err != nil {
		return nil, err
	}
	for _, d := range found {
		if strings.EqualFold(filepath.Base(d.Path), title+".lib.pen") || (d.System && strings.EqualFold(d.Name, title)) {
			return nil, fmt.Errorf("create_design_system: the project already has a design system named %q (%s)", d.Name, filepath.Base(d.Path))
		}
	}
	path, err := projects.CreateProjectDesignSystem(project, title)
	if err != nil {
		return nil, fmt.Errorf("create_design_system: %w", err)
	}
	opened, err := h.openDesign(path)
	if err != nil {
		return nil, fmt.Errorf("created %s but could not open it: %w", path, err)
	}
	return map[string]any{"ok": true, "filePath": opened, "designSystem": title}, nil
}

// findProjectSystem returns the file of the project's design system that
// system names: its name, file name without extension, file name or path.
func findProjectSystem(project projects.Project, system string) (string, error) {
	designs, err := projects.DiscoverDesigns(project)
	if err != nil {
		return "", err
	}
	var available []string
	for _, design := range designs {
		if !design.System || design.Err != nil {
			continue
		}
		base := strings.TrimSuffix(filepath.Base(design.Path), ".pen")
		base = strings.TrimSuffix(base, ".lib")
		if strings.EqualFold(system, design.Name) || strings.EqualFold(system, base) || strings.EqualFold(system, filepath.Base(design.Path)) ||
			system != "" && canonicalDocumentPath(system) == canonicalDocumentPath(design.Path) {
			return design.Path, nil
		}
		available = append(available, design.Name)
	}
	return "", fmt.Errorf("design system %q not found in this project; available: %s", system, strings.Join(available, ", "))
}

func createDesignUsingSystem(project projects.Project, name, system string) (string, error) {
	path, err := findProjectSystem(project, system)
	if err != nil {
		return "", err
	}
	source, err := pen.ReadDesignSystem(path)
	if err != nil {
		return "", err
	}
	return projects.CreateNamedDesignUsingSystem(project, name, path, projects.DefaultModes(source))
}

// registeredProjects are the projects a path may belong to: the app's, or the
// one a headless host serves.
func (h *toolHost) registeredProjects() ([]projects.Project, error) {
	if h.projects != nil {
		return h.projects(), nil
	}
	return projects.Load()
}

// projectDesignFile checks that path is a .pen file in a registered project's
// .pen folder and returns that project.
func (h *toolHost) projectDesignFile(path string) (projects.Project, error) {
	if path == "" {
		return projects.Project{}, errors.New("filePath required")
	}
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Ext(path), ".pen") {
		return projects.Project{}, fmt.Errorf("%q is not the absolute path of a .pen design", path)
	}
	registered, err := h.registeredProjects()
	if err != nil {
		return projects.Project{}, err
	}
	project := projectForDocument(registered, path)
	if project == nil {
		return projects.Project{}, fmt.Errorf("%s is not in a Penpoc project's .pen folder", path)
	}
	if _, err := os.Stat(path); err != nil {
		return projects.Project{}, err
	}
	return *project, nil
}

// openProjectFile opens a project design in the editor, or focuses it when it
// is open, and returns the path its session is registered under.
func (h *toolHost) openProjectFile(path string) (string, error) {
	if h.openDesign == nil {
		return "", errors.New("opening a design needs the Penpoc editor")
	}
	if _, err := h.projectDesignFile(path); err != nil {
		return "", err
	}
	return h.openDesign(path)
}

func (h *toolHost) openDesignTool(payload json.RawMessage) (any, error) {
	var p struct {
		FilePath string `json:"filePath"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, fmt.Errorf("open_design: invalid payload: %w", err)
	}
	opened, err := h.openProjectFile(p.FilePath)
	if err != nil {
		return nil, fmt.Errorf("open_design: %w", err)
	}
	return map[string]any{"ok": true, "filePath": opened}, nil
}

// pickOrOpen is pick for tools that edit a design: a project design that is
// not open yet is opened in the editor first.
func (h *toolHost) pickOrOpen(turn *agentTurn, filePath string) (*session, error) {
	s, err := h.pick(turn, filePath)
	if err == nil || filePath == "" {
		return s, err
	}
	if _, ok := h.sessions[filePath]; ok {
		return s, err
	}
	opened, openErr := h.openProjectFile(filePath)
	if openErr != nil {
		return nil, fmt.Errorf("%w (and it could not be opened: %v)", err, openErr)
	}
	return h.pick(turn, opened)
}

func (h *toolHost) renameDesignTool(payload json.RawMessage) (any, error) {
	var p struct {
		FilePath string `json:"filePath"`
		Name     string `json:"name"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, fmt.Errorf("rename_design: invalid payload: %w", err)
	}
	if h.renameDesign == nil {
		return nil, errors.New("rename_design needs the Penpoc editor")
	}
	project, err := h.projectDesignFile(p.FilePath)
	if err != nil {
		return nil, fmt.Errorf("rename_design: %w", err)
	}
	name := strings.TrimSuffix(strings.TrimSpace(p.Name), ".pen")
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) || strings.HasSuffix(name, ".lib") {
		return nil, fmt.Errorf("rename_design: %q is not a valid design name", p.Name)
	}
	found, err := projects.DiscoverDesigns(project)
	if err != nil {
		return nil, err
	}
	for _, d := range found {
		if canonicalDocumentPath(d.Path) != canonicalDocumentPath(p.FilePath) {
			continue
		}
		if d.System {
			return nil, errors.New("rename_design: design systems cannot be renamed; designs attached to one import it by file name")
		}
		target := filepath.Join(filepath.Dir(p.FilePath), name+".pen")
		if target == p.FilePath {
			return map[string]any{"ok": true, "filePath": p.FilePath}, nil
		}
		if _, err := os.Lstat(target); err == nil {
			return nil, fmt.Errorf("rename_design: %s already exists", filepath.Base(target))
		}
		renamed, err := h.renameDesign(p.FilePath, target)
		if err != nil {
			return nil, fmt.Errorf("rename_design: %w", err)
		}
		h.followRename(p.FilePath, renamed)
		return map[string]any{"ok": true, "filePath": renamed, "previousFilePath": p.FilePath}, nil
	}
	return nil, fmt.Errorf("rename_design: %s is not a design in project %s", p.FilePath, project.Name)
}

// followRename moves the design's tool registration and turn bookkeeping to
// its new path now; the editor's own registration follows asynchronously.
func (h *toolHost) followRename(from, to string) {
	key := h.sessionKey(from)
	if s := h.sessions[key]; s != nil {
		h.registerSession(key, to, s)
	}
	for _, turn := range h.turns {
		for i, path := range turn.paths {
			if path == key || path == from {
				turn.paths[i] = to
			}
		}
	}
}
