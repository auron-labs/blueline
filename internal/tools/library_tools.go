package tools

// library_tools.go implements the component library tools that find, create
// and add libraries and let a design use them: list_libraries, create_library,
// add_library_to_project, use_library and stop_using_library. Binding and
// updating are in library_binding_tool.go and library_update_tools.go.
//
// A library exists twice: the global copy in the app data store, and a copy
// vendored into each project that added it. Designs import only the vendored
// copy, so tools name a library of the project (library) or of the store
// (libraryId).

import (
	"errors"
	"fmt"
	"maquette/internal/libraries"
	"maquette/internal/libraries/seed"
	"maquette/internal/mqt"
	"maquette/internal/projects"
	"maquette/internal/session"
	"path/filepath"
	"slices"
	"strings"
)

// UseLibraryStore makes the host read and write component libraries in store
// instead of the per-user one, for tests and embedders.
func (h *Host) UseLibraryStore(store libraries.Store) { h.libStore = &store }

func (h *Host) libraryStore() (libraries.Store, error) {
	if h.libStore != nil {
		return *h.libStore, nil
	}
	return libraries.DefaultStore()
}

// decodeOptional is decode for a payload whose fields are all optional, which
// a client may send as nothing or null.
func decodeOptional[T any](c *toolCall, invalid func(error) error) (T, error) {
	var p T
	if len(c.payload) == 0 || string(c.payload) == "null" {
		return p, nil
	}
	return decode[T](c, invalid)
}

// projectAt is the project projectPath names, or the tool's usual project when
// it is empty. An agent turn reaches only its own project.
func (c *toolCall) projectAt(projectPath string) (projects.Project, error) {
	if projectPath == "" {
		return c.project(c.turn)
	}
	registered, err := c.env.RegisteredProjects()
	if err != nil {
		return projects.Project{}, err
	}
	want := mqt.CanonicalDocumentPath(projectPath)
	for _, p := range registered {
		if mqt.CanonicalDocumentPath(p.Path) != want {
			continue
		}
		if c.turn != nil && (c.turn.project == nil || mqt.CanonicalDocumentPath(c.turn.project.Path) != want) {
			return projects.Project{}, c.turn.scopeError(projectPath)
		}
		return p, nil
	}
	return projects.Project{}, fmt.Errorf("%s is not a registered Maquette project", projectPath)
}

// findVendored is the project's vendored library that ref names: its folder
// name, library name, id or document path.
func findVendored(project projects.Project, ref string) (projects.VendoredLibrary, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return projects.VendoredLibrary{}, errors.New("library required")
	}
	vendored, err := projects.DiscoverLibraries(project)
	if err != nil {
		return projects.VendoredLibrary{}, err
	}
	var names []string
	for _, lib := range vendored {
		if strings.EqualFold(ref, lib.Slug) || lib.Err == nil && (strings.EqualFold(ref, lib.Name) || ref == lib.ID) ||
			filepath.IsAbs(ref) && mqt.CanonicalDocumentPath(ref) == mqt.CanonicalDocumentPath(lib.Path) {
			return lib, nil
		}
		names = append(names, lib.Slug)
	}
	if len(names) == 0 {
		return projects.VendoredLibrary{}, fmt.Errorf("library %q is not in project %s, which has none; add one with add_library_to_project", ref, project.Name)
	}
	return projects.VendoredLibrary{}, fmt.Errorf("library %q is not in project %s; available: %s", ref, project.Name, strings.Join(names, ", "))
}

// findGlobal is the stored library that ref names: its id, or its name when
// only one has it.
func findGlobal(store libraries.Store, ref string) (libraries.Library, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return libraries.Library{}, errors.New("libraryId required")
	}
	stored, err := store.List()
	if err != nil {
		return libraries.Library{}, err
	}
	var byName []libraries.Library
	for _, lib := range stored {
		if lib.Err != nil {
			continue
		}
		if lib.ID == ref {
			return lib, nil
		}
		if strings.EqualFold(lib.Name, ref) {
			byName = append(byName, lib)
		}
	}
	switch len(byName) {
	case 1:
		return byName[0], nil
	case 0:
		return libraries.Library{}, fmt.Errorf("no library %q in the library store; list_libraries shows what is available", ref)
	}
	return libraries.Library{}, fmt.Errorf("%d libraries are named %q; pass the libraryId from list_libraries", len(byName), ref)
}

// libraryDocument is the library document at path: the open session's, else
// the file's.
func (h *Host) libraryDocument(path string) (*mqt.Document, error) {
	if s := h.Session(path); s != nil {
		return s.Doc, nil
	}
	return LoadDesign(path)
}

type componentEntry struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func componentEntries(d *mqt.Document) []componentEntry {
	entries := []componentEntry{}
	for _, n := range d.Components() {
		entries = append(entries, componentEntry{ID: n.ID, Name: n.Label()})
	}
	return entries
}

func statusEntry(status projects.LibraryStatus) map[string]any {
	out := map[string]any{
		"upToDate": status.UpToDate(), "updateAvailable": status.UpdateAvailable,
		"locallyModified": status.LocallyModified, "sourceMissing": status.SourceMissing,
	}
	if status.GlobalRevision > 0 {
		out["globalRevision"] = status.GlobalRevision
	}
	if status.SourceErr != nil {
		out["sourceError"] = status.SourceErr.Error()
	}
	return out
}

// vendoredEntry describes a project's library: where it is, how it compares
// with its source, its contract with the current bindings, and its components.
func (c *toolCall) vendoredEntry(lib projects.VendoredLibrary, store libraries.Store) map[string]any {
	entry := map[string]any{"slug": lib.Slug, "name": lib.Name, "filePath": lib.Path}
	if lib.Err != nil {
		entry["error"] = lib.Err.Error()
		return entry
	}
	entry["id"], entry["revision"] = lib.ID, lib.Revision
	if status, err := projects.CheckLibrary(lib, store); err == nil {
		entry["status"] = statusEntry(status)
	}
	doc, err := c.libraryDocument(lib.Path)
	if err != nil {
		entry["error"] = err.Error()
		return entry
	}
	meta := doc.ComponentLibrary()
	if meta.Description != "" {
		entry["description"] = meta.Description
	}
	entry["contract"] = doc.ContractState()
	entry["components"] = componentEntries(doc)
	if bi := meta.BindingImport; bi != nil {
		entry["designSystem"] = designSystemEntry(doc.ImportPath(bi.Alias))
	}
	return entry
}

func designSystemEntry(path string) map[string]any {
	name := strings.TrimSuffix(strings.TrimSuffix(filepath.Base(path), ".mqt"), ".lib")
	if system, err := mqt.ReadDesignSystem(path); err == nil && system.DesignSystem() != nil && system.DesignSystem().Title != "" {
		name = system.DesignSystem().Title
	}
	return map[string]any{"name": name, "filePath": path}
}

func (c *toolCall) listLibraries() (any, error) {
	p, err := decodeOptional[struct {
		ProjectPath string `json:"projectPath"`
	}](c, invalidPayload("list_libraries"))
	if err != nil {
		return nil, err
	}
	store, err := c.libraryStore()
	if err != nil {
		return nil, fmt.Errorf("list_libraries: %w", err)
	}
	stored, err := store.List()
	if err != nil {
		return nil, fmt.Errorf("list_libraries: %w", err)
	}
	project, projectErr := c.projectAt(p.ProjectPath)
	if p.ProjectPath != "" && projectErr != nil {
		return nil, fmt.Errorf("list_libraries: %w", projectErr)
	}
	vendored := []projects.VendoredLibrary{}
	if projectErr == nil {
		if vendored, err = projects.DiscoverLibraries(project); err != nil {
			return nil, fmt.Errorf("list_libraries: %w", err)
		}
	}

	global := []map[string]any{}
	for _, lib := range stored {
		entry := map[string]any{"id": lib.ID, "name": lib.Name, "filePath": lib.Path}
		if lib.Err != nil {
			entry["error"] = lib.Err.Error()
			global = append(global, entry)
			continue
		}
		entry["revision"], entry["contractTokens"] = lib.Revision, lib.Contract
		if lib.Description != "" {
			entry["description"] = lib.Description
		}
		if _, doc, err := store.Read(lib.ID); err == nil {
			entry["components"] = componentEntries(doc)
		}
		if projectErr == nil {
			entry["inProject"] = slices.ContainsFunc(vendored, func(v projects.VendoredLibrary) bool { return v.ID == lib.ID })
		}
		global = append(global, entry)
	}
	result := map[string]any{"global": global}
	if projectErr != nil {
		result["note"] = "No project is active, so only the global libraries are listed: " + projectErr.Error()
		return result, nil
	}
	inProject := []map[string]any{}
	for _, lib := range vendored {
		inProject = append(inProject, c.vendoredEntry(lib, store))
	}
	result["project"] = map[string]any{"name": project.Name, "path": project.Path, "libraries": inProject}
	return result, nil
}

// contractArg is one token of create_library's contract.
type contractArg struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Description string `json:"description"`
	Default     any    `json:"default"`
}

func (c contractArg) value() (any, error) {
	if c.Default == nil {
		return nil, nil
	}
	return mqt.ParseLiteral(c.Type, fmt.Sprint(c.Default))
}

// editStoredLibrary applies fn to the stored library's document and saves it,
// sealing the new revision.
func editStoredLibrary(lib libraries.Library, fn func(*mqt.Document) error) error {
	doc, err := LoadDesign(lib.Path)
	if err != nil {
		return err
	}
	if err := fn(doc); err != nil {
		return err
	}
	return libraries.Save(lib.Path, doc)
}

// withContract replaces the starter contract with the one the caller asked for.
func withContract(doc *mqt.Document, contract []contractArg) error {
	meta := doc.ComponentLibrary()
	for _, token := range slices.Clone(meta.Contract) {
		if err := doc.RemoveContractToken(token.Name, true); err != nil {
			return err
		}
	}
	for _, token := range contract {
		value, err := token.value()
		if err != nil {
			return fmt.Errorf("contract token %s: %w", token.Name, err)
		}
		if err := doc.AddContractToken(token.Name, token.Type, token.Description, value); err != nil {
			return err
		}
	}
	return nil
}

func (c *toolCall) createLibrary() (any, error) {
	p, err := decode[struct {
		Name        string        `json:"name"`
		Description string        `json:"description"`
		Contract    []contractArg `json:"contract"`
		Starter     string        `json:"starter"`
	}](c, invalidPayload("create_library"))
	if err != nil {
		return nil, err
	}
	if p.Starter != "" {
		return c.installStarterLibrary(p.Starter, p.Name != "" || p.Description != "" || p.Contract != nil)
	}
	if strings.TrimSpace(p.Name) == "" {
		return nil, errors.New("create_library: name required")
	}
	store, err := c.libraryStore()
	if err != nil {
		return nil, fmt.Errorf("create_library: %w", err)
	}
	// Check the contract before anything is written.
	if p.Contract != nil {
		if err := withContract(mqt.NewComponentLibrary("check", "check"), p.Contract); err != nil {
			return nil, fmt.Errorf("create_library: %w", err)
		}
	}
	lib, err := store.CreateWith(p.Name, func(doc *mqt.Document) error {
		doc.ComponentLibrary().Description = strings.TrimSpace(p.Description)
		if p.Contract == nil {
			return nil
		}
		return withContract(doc, p.Contract)
	})
	if err != nil {
		return nil, fmt.Errorf("create_library: %w", err)
	}
	// Open the library so execute and save reach it, and let this turn do so
	// although the store is outside its project.
	opened, err := c.env.OpenDesign(lib.Path)
	if err != nil {
		return nil, fmt.Errorf("created library %s (%s) but could not open it: %w", lib.Name, lib.Path, err)
	}
	if c.turn != nil {
		c.turn.grant(opened)
		c.turn.grant(lib.Path)
	}
	doc, err := c.libraryDocument(opened)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"ok": true, "id": lib.ID, "name": lib.Name, "filePath": opened,
		"contract": doc.ContractState(),
		"next":     "Build reusable components in this file with execute (reusable: true; fill and style with the contract tokens, e.g. \"$primary\"), then save it, and add it to a project with add_library_to_project.",
	}, nil
}

// installStarterLibrary is create_library {starter}: it installs the bundled
// starter kit into the store, or returns the copy already installed.
func (c *toolCall) installStarterLibrary(key string, extra bool) (any, error) {
	if key != seed.StarterKey {
		return nil, fmt.Errorf("create_library: unknown starter %q; the only starter is %q", key, seed.StarterKey)
	}
	if extra {
		return nil, errors.New("create_library: a starter library has a fixed name, description and contract; pass only starter, or omit it to create your own")
	}
	store, err := c.libraryStore()
	if err != nil {
		return nil, fmt.Errorf("create_library: %w", err)
	}
	lib, installed, err := store.InstallStarter()
	if err != nil {
		return nil, fmt.Errorf("create_library: %w", err)
	}
	if !installed {
		return map[string]any{
			"ok": true, "installed": false, "id": lib.ID, "name": lib.Name, "filePath": lib.Path, "revision": lib.Revision,
			"note": "The starter library is already installed and may have been edited, so it was left as it is. Add it with add_library_to_project {libraryId}.",
		}, nil
	}
	return map[string]any{
		"ok": true, "installed": true, "id": lib.ID, "name": lib.Name, "filePath": lib.Path, "revision": lib.Revision,
		"next": "Add it to a project with add_library_to_project {libraryId}, then use_library and bind_library_tokens to theme it with the project's design system.",
	}, nil
}

func (c *toolCall) addLibraryToProject() (any, error) {
	p, err := decode[struct {
		ProjectPath string `json:"projectPath"`
		LibraryID   string `json:"libraryId"`
	}](c, invalidPayload("add_library_to_project"))
	if err != nil {
		return nil, err
	}
	project, err := c.projectAt(p.ProjectPath)
	if err != nil {
		return nil, fmt.Errorf("add_library_to_project: %w", err)
	}
	store, err := c.libraryStore()
	if err != nil {
		return nil, fmt.Errorf("add_library_to_project: %w", err)
	}
	global, err := findGlobal(store, p.LibraryID)
	if err != nil {
		return nil, fmt.Errorf("add_library_to_project: %w", err)
	}
	if s := c.Session(global.Path); s != nil && s.WS.Dirty {
		return nil, fmt.Errorf("add_library_to_project: %s has unsaved changes; save %s first so the project gets them", global.Name, global.Path)
	}
	vendored, err := projects.AddLibrary(project, store, global.ID)
	if err != nil {
		return nil, fmt.Errorf("add_library_to_project: %w", err)
	}
	return map[string]any{
		"ok": true, "library": c.vendoredEntry(vendored, store),
		"next": "Call use_library {filePath, library} for each design that should place its components, then bind_library_tokens to theme it with a design system.",
	}, nil
}

// designAndLibrary opens the design and finds the library of its project.
func (c *toolCall) designAndLibrary(tool, filePath, ref string) (*session.Session, projects.VendoredLibrary, error) {
	project, err := c.projectDesignFile(filePath)
	if err != nil {
		return nil, projects.VendoredLibrary{}, fmt.Errorf("%s: %w", tool, err)
	}
	lib, err := findVendored(project, ref)
	if err != nil {
		return nil, lib, fmt.Errorf("%s: %w", tool, err)
	}
	if lib.Err != nil {
		return nil, lib, fmt.Errorf("%s: library %s is unusable: %w", tool, lib.Slug, lib.Err)
	}
	s, err := c.pickOrOpen(c.turn, filePath)
	if err != nil {
		return nil, lib, fmt.Errorf("%s: %w", tool, err)
	}
	return s, lib, nil
}

func (c *toolCall) useLibrary() (any, error) {
	const required = "use_library: filePath and library required"
	p, err := decode[struct {
		FilePath string `json:"filePath"`
		Library  string `json:"library"`
	}](c, fixedError(required))
	if err != nil || p.FilePath == "" || strings.TrimSpace(p.Library) == "" {
		return nil, errors.New(required)
	}
	s, lib, err := c.designAndLibrary("use_library", p.FilePath, p.Library)
	if err != nil {
		return nil, err
	}
	if s.Doc.ComponentLibrary() != nil {
		return nil, fmt.Errorf("use_library: %s is a component library; use a library in a design", p.FilePath)
	}
	if aliases := s.Doc.ImportAliases(lib.Path); len(aliases) > 0 {
		return c.useResult(s, p.FilePath, lib, aliases[0], true), nil
	}
	alias := ""
	_, err = c.edit(p.FilePath, s, func() (any, error) {
		var err error
		alias, err = s.WS.UseLibrary(lib.Path)
		return nil, err
	})
	if err != nil {
		return nil, fmt.Errorf("use_library: %w; nothing was changed", err)
	}
	return c.useResult(s, p.FilePath, lib, alias, false), nil
}

func (c *toolCall) useResult(s *session.Session, filePath string, lib projects.VendoredLibrary, alias string, unchanged bool) any {
	out := map[string]any{"ok": true, "filePath": filePath, "library": lib.Name, "alias": alias}
	if unchanged {
		out["unchanged"] = true
	}
	for _, context := range s.Doc.LibraryContexts() {
		if context.Alias == alias {
			out["components"], out["contract"] = context.Components, context.Contract
		}
	}
	out["next"] = fmt.Sprintf("Place components with doc.create(\"ref\", {ref: \"%s:<component id>\"}); bind the library's tokens to the design system with bind_library_tokens.", alias)
	return out
}

func (c *toolCall) stopUsingLibrary() (any, error) {
	const required = "stop_using_library: filePath and library required"
	p, err := decode[struct {
		FilePath string `json:"filePath"`
		Library  string `json:"library"`
	}](c, fixedError(required))
	if err != nil || p.FilePath == "" || strings.TrimSpace(p.Library) == "" {
		return nil, errors.New(required)
	}
	s, lib, err := c.designAndLibrary("stop_using_library", p.FilePath, p.Library)
	if err != nil {
		return nil, err
	}
	if len(s.Doc.ImportAliases(lib.Path)) == 0 {
		return map[string]any{"ok": true, "filePath": p.FilePath, "library": lib.Name, "unchanged": true}, nil
	}
	_, err = c.edit(p.FilePath, s, func() (any, error) { return nil, s.WS.StopUsingLibrary(lib.Path) })
	if err != nil {
		return nil, fmt.Errorf("stop_using_library: %w; nothing was changed", err)
	}
	return map[string]any{"ok": true, "filePath": p.FilePath, "library": lib.Name}, nil
}

// librarySummaries lists the libraries a design imports for get_app_state:
// the full catalogue is in get_style.
func librarySummaries(d *mqt.Document) []map[string]any {
	var out []map[string]any
	for _, lib := range d.LibraryContexts() {
		bound, unbound := []string{}, []string{}
		for _, token := range lib.Contract {
			if token.Bound {
				bound = append(bound, token.Name)
			} else {
				unbound = append(unbound, token.Name)
			}
		}
		out = append(out, map[string]any{
			"alias": lib.Alias, "name": lib.Name, "components": lib.ComponentCount,
			"boundTokens": bound, "unboundTokens": unbound,
		})
	}
	return out
}

// projectLibraries lists the project's vendored libraries for get_app_state.
func (c *toolCall) projectLibraries(project projects.Project) []map[string]any {
	vendored, err := projects.DiscoverLibraries(project)
	if err != nil {
		return nil
	}
	store, storeErr := c.libraryStore()
	var out []map[string]any
	for _, lib := range vendored {
		entry := map[string]any{"slug": lib.Slug, "name": lib.Name, "filePath": lib.Path}
		if lib.Err != nil {
			entry["error"] = lib.Err.Error()
		} else if storeErr == nil {
			if status, err := projects.CheckLibrary(lib, store); err == nil {
				entry["status"] = statusEntry(status)
			}
		}
		out = append(out, entry)
	}
	return out
}
