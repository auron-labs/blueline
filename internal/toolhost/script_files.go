package toolhost

// script_files.go: the tools that write and delete a project's script and
// data files, which the script nodes of its designs read. They exist because
// an agent in the panel often cannot write files itself, and they keep the
// open designs in step: every design that uses the file runs again.

import (
	"blueline/internal/atomicfile"
	"blueline/internal/ble"
	"blueline/internal/designfile"
	"blueline/internal/jsrun"
	"blueline/internal/projects"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// projectFile is a file of a project's .blueline folder named by a tool call.
type projectFile struct {
	project projects.Project
	rel     string // slash-separated, relative to .blueline
	path    string // absolute
}

// projectFile resolves rel, a path relative to the project's .blueline
// folder, for tool. Only scripts/**/*.ts and data/**/*.json are files an agent
// may write, and an agent turn may reach only its own project.
func (c *toolCall) projectFile(tool, rel string) (projectFile, error) {
	project, err := c.project(c.turn, c.root)
	if err != nil {
		return projectFile{}, fmt.Errorf("%s: %w", tool, err)
	}
	if err := validateProjectFilePath(rel); err != nil {
		return projectFile{}, fmt.Errorf("%s: %w", tool, err)
	}
	file := projectFile{project: project, rel: rel, path: filepath.Join(projects.DesignDir(project.Path), filepath.FromSlash(rel))}
	if c.turn != nil && !c.turn.allows(file.path) {
		return projectFile{}, c.turn.scopeError(file.path)
	}
	return file, nil
}

func validateProjectFilePath(rel string) error {
	const want = "path must be scripts/<name>.ts or data/<name>.json, relative to the project's .blueline folder"
	if rel == "" || strings.ContainsAny(rel, `\:`) || strings.HasPrefix(rel, "/") {
		return errors.New(want)
	}
	segments := strings.Split(rel, "/")
	for _, s := range segments {
		if s == "" || s == "." || s == ".." {
			return errors.New(want)
		}
	}
	switch ext := path.Ext(rel); {
	case len(segments) > 1 && segments[0] == "scripts" && ext == ".ts":
	case len(segments) > 1 && segments[0] == "data" && ext == ".json":
	default:
		return errors.New(want)
	}
	return nil
}

func (c *toolCall) writeProjectFile() (any, error) {
	p, err := decode[struct {
		Path    string  `json:"path"`
		Content *string `json:"content"`
	}](c, invalidPayload("write_project_file"))
	if err != nil {
		return nil, err
	}
	if p.Content == nil {
		return nil, errors.New("write_project_file: content required")
	}
	file, err := c.projectFile("write_project_file", p.Path)
	if err != nil {
		return nil, err
	}
	if err := jsrun.Validate(file.rel, *p.Content); err != nil {
		return nil, fmt.Errorf("write_project_file: nothing written: %w", err)
	}
	if err := projects.Initialize(file.project); err != nil {
		return nil, fmt.Errorf("write_project_file: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(file.path), 0o750); err != nil {
		return nil, fmt.Errorf("write_project_file: %w", err)
	}
	if err := atomicfile.WriteFile(file.path, []byte(*p.Content), 0o644); err != nil {
		return nil, fmt.Errorf("write_project_file: %w", err)
	}
	if strings.HasSuffix(file.rel, ".ts") {
		if err := writeScriptTypes(file.project); err != nil {
			return nil, fmt.Errorf("write_project_file: wrote %s but not its type files: %w", file.rel, err)
		}
	}
	return c.refreshScripts(file), nil
}

func (c *toolCall) deleteProjectFile() (any, error) {
	p, err := decode[struct {
		Path string `json:"path"`
	}](c, invalidPayload("delete_project_file"))
	if err != nil {
		return nil, err
	}
	file, err := c.projectFile("delete_project_file", p.Path)
	if err != nil {
		return nil, err
	}
	if err := os.Remove(file.path); err != nil {
		return nil, fmt.Errorf("delete_project_file: %w", err)
	}
	return c.refreshScripts(file), nil
}

// refreshScripts lays out the project's open designs again after file
// changed, and reports each script node that uses it with what its run did
// now.
func (c *toolCall) refreshScripts(file projectFile) map[string]any {
	usedBy := []map[string]any{}
	for designPath, s := range c.sessions {
		if !file.project.Contains(designPath) {
			continue
		}
		s.InvalidateLayout()
		s.Redraw()
		for _, run := range s.ScriptRuns() {
			if !run.Run.Uses(file.path) {
				continue
			}
			use := map[string]any{"filePath": designPath, "nodeId": run.Node.ID, "children": len(run.Run.Children)}
			if run.Run.Err != nil {
				use["error"] = run.Run.Err.Error()
			}
			if len(run.Run.Logs) > 0 {
				use["logs"] = run.Run.Logs
			}
			usedBy = append(usedBy, use)
		}
	}
	return map[string]any{"filePath": file.path, "usedBy": usedBy}
}

// writeScriptTypes writes the declarations and tsconfig that let tsc and
// editors check the project's scripts, leaving a file alone when it is
// already right.
func writeScriptTypes(project projects.Project) error {
	var docs []*ble.Document
	found, err := projects.DiscoverDesigns(project)
	if err != nil {
		return err
	}
	for _, d := range found {
		if d.Err != nil {
			continue
		}
		if doc, err := designfile.Load(d.Path); err == nil {
			docs = append(docs, doc)
		}
	}
	root := projects.DesignDir(project.Path)
	for name, content := range map[string]string{
		"types/blueline.d.ts": ble.ScriptTypes,
		"types/project.d.ts":  ble.ProjectScriptTypes(docs),
		"tsconfig.json":       ble.ScriptTSConfig,
	} {
		target := filepath.Join(root, filepath.FromSlash(name))
		if current, err := os.ReadFile(target); err == nil && string(current) == content { //nolint:gosec // G304: a fixed name inside the project's .blueline folder
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
			return fmt.Errorf("create project folder: %w", err)
		}
		if err := atomicfile.WriteFile(target, []byte(content), 0o644); err != nil {
			return err
		}
	}
	return nil
}
