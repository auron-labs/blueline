package toolhost

// library_binding_tool.go implements bind_library_tokens: binding a vendored
// component library's token contract to the project's design system.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"maquette/internal/mqt"
	"maquette/internal/projects"
	"slices"
	"strings"
)

type bindLibraryArgs struct {
	ProjectPath  string                     `json:"projectPath"`
	Library      string                     `json:"library"`
	DesignSystem string                     `json:"designSystem"`
	Bindings     map[string]json.RawMessage `json:"bindings"`
	AutoMatch    bool                       `json:"autoMatch"`
	Unbind       []string                   `json:"unbind"`
}

// bindingTarget reads one binding: a design-system token name ("brand" or
// "$brand"), or {token} or {literal}.
func bindingTarget(contract mqt.ContractToken, raw json.RawMessage) (mqt.BindingTarget, error) {
	var token string
	if err := json.Unmarshal(raw, &token); err == nil {
		token = strings.TrimPrefix(strings.TrimSpace(token), "$")
		if token == "" {
			return mqt.BindingTarget{}, errors.New("token name is empty")
		}
		return mqt.BindingTarget{Token: token}, nil
	}
	var object struct {
		Token   *string `json:"token"`
		Literal any     `json:"literal"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&object); err != nil || (object.Token == nil) == (object.Literal == nil) {
		return mqt.BindingTarget{}, errors.New(`use a design-system token name, {"token": name} or {"literal": value}`)
	}
	if object.Token != nil {
		return bindingTarget(contract, json.RawMessage(fmt.Sprintf("%q", *object.Token)))
	}
	literal, err := mqt.ParseLiteral(contract.Type, fmt.Sprint(object.Literal))
	if err != nil {
		return mqt.BindingTarget{}, err
	}
	return mqt.BindingTarget{Literal: literal}, nil
}

// bindingTargets checks every requested binding and unbinding against the
// library's contract before anything changes.
func bindingTargets(meta *mqt.ComponentLibraryMetadata, p bindLibraryArgs) (map[string]mqt.BindingTarget, error) {
	targets := map[string]mqt.BindingTarget{}
	for name, raw := range p.Bindings {
		i := meta.ContractIndex(name)
		if i < 0 {
			return nil, fmt.Errorf("%s is not a contract token of %s; its tokens are %s", name, meta.Name, contractNames(meta))
		}
		target, err := bindingTarget(meta.Contract[i], raw)
		if err != nil {
			return nil, fmt.Errorf("binding for %s: %w", name, err)
		}
		targets[name] = target
	}
	for _, name := range p.Unbind {
		if _, bound := meta.Bindings[name]; !bound {
			return nil, fmt.Errorf("%s is not bound, so it cannot be unbound", name)
		}
		if _, both := targets[name]; both {
			return nil, fmt.Errorf("%s is both bound and unbound", name)
		}
	}
	return targets, nil
}

func contractNames(meta *mqt.ComponentLibraryMetadata) string {
	names := make([]string, len(meta.Contract))
	for i, token := range meta.Contract {
		names[i] = token.Name
	}
	return strings.Join(names, ", ")
}

// bindingSystem is the design system to bind to: the one named, else the one
// the library is already bound to, else the project's only one.
func bindingSystem(project projects.Project, doc *mqt.Document, name string) (string, error) {
	if name != "" {
		return findProjectSystem(project, name)
	}
	if bi := doc.ComponentLibrary().BindingImport; bi != nil {
		return doc.ImportPath(bi.Alias), nil
	}
	found, err := projects.DiscoverDesigns(project)
	if err != nil {
		return "", err
	}
	var systems []projects.Design
	for _, d := range found {
		if d.System && d.Err == nil {
			systems = append(systems, d)
		}
	}
	if len(systems) == 1 {
		return systems[0].Path, nil
	}
	if len(systems) == 0 {
		return "", errors.New("the project has no design system to bind to; create one with create_design_system")
	}
	names := make([]string, len(systems))
	for i, s := range systems {
		names[i] = s.Name
	}
	return "", fmt.Errorf("the project has several design systems (%s); pass designSystem", strings.Join(names, ", "))
}

func (c *toolCall) bindLibraryTokens() (any, error) {
	p, err := decode[bindLibraryArgs](c, invalidPayload("bind_library_tokens"))
	if err != nil {
		return nil, err
	}
	fail := func(err error) (any, error) { return nil, fmt.Errorf("bind_library_tokens: %w", err) }
	if len(p.Bindings) == 0 && len(p.Unbind) == 0 && !p.AutoMatch {
		return fail(errors.New("nothing to do: pass bindings, unbind, or autoMatch to get proposals"))
	}
	project, err := c.projectAt(p.ProjectPath)
	if err != nil {
		return fail(err)
	}
	lib, err := findVendored(project, p.Library)
	if err != nil {
		return fail(err)
	}
	if lib.Err != nil {
		return fail(fmt.Errorf("library %s is unusable: %w", lib.Slug, lib.Err))
	}
	doc, err := c.libraryDocument(lib.Path)
	if err != nil {
		return fail(err)
	}
	targets, err := bindingTargets(doc.ComponentLibrary(), p)
	if err != nil {
		return fail(err)
	}
	needsSystem := p.AutoMatch || slices.ContainsFunc(slices.Collect(maps.Values(targets)), func(t mqt.BindingTarget) bool { return t.Token != "" })
	systemPath := ""
	if needsSystem {
		if systemPath, err = bindingSystem(project, doc, p.DesignSystem); err != nil {
			return fail(err)
		}
	}

	unbind := p.Unbind
	if len(unbind) > 0 {
		err = c.EditLibrary(lib.Path, func(ws *mqt.Workspace) error { return ws.UnbindContract(unbind...) })
		if err != nil {
			return fail(fmt.Errorf("%w; nothing was changed", err))
		}
	}
	if len(targets) > 0 {
		err = c.EditLibrary(lib.Path, func(ws *mqt.Workspace) error { return ws.BindContract(systemPath, targets) })
		if err != nil {
			return fail(fmt.Errorf("%w; bindings were not applied", err))
		}
	}

	if doc, err = c.libraryDocument(lib.Path); err != nil {
		return fail(err)
	}
	result := map[string]any{
		"ok": true, "library": lib.Name, "slug": lib.Slug, "filePath": lib.Path,
		"bound": slices.Sorted(maps.Keys(targets)), "unbound": slices.Sorted(slices.Values(unbind)),
		"contract": doc.ContractState(),
	}
	if systemPath != "" {
		result["designSystem"] = designSystemEntry(systemPath)
	}
	var issues []string
	for _, state := range doc.ContractState() {
		if state.Issue != "" {
			issues = append(issues, state.Name+": "+state.Issue)
		}
	}
	if len(issues) > 0 {
		result["issues"] = issues
	}
	if p.AutoMatch {
		system, err := mqt.OpenBindingSystem(systemPath)
		if err != nil {
			return fail(err)
		}
		c.addProposals(result, doc, system)
	}
	return result, nil
}

// addProposals reports the matches autoMatch found for the unbound tokens.
// They are proposals: nothing is applied until the caller passes them back as
// bindings.
func (c *toolCall) addProposals(result map[string]any, doc, system *mqt.Document) {
	proposed := doc.ProposeBindings(system)
	proposals := make([]map[string]any, 0, len(proposed))
	suggested := map[string]string{}
	for _, proposal := range proposed {
		proposals = append(proposals, map[string]any{
			"contract": proposal.Contract, "token": proposal.Token, "reason": proposal.Reason,
			"type": system.Variables[proposal.Token].Type,
		})
		suggested[proposal.Contract] = proposal.Token
	}
	result["proposals"] = proposals
	if len(proposals) > 0 {
		result["suggestedBindings"] = suggested
		result["note"] = "These matches are proposals; nothing was applied. Check them (or ask the user), then call bind_library_tokens again with the bindings you accept."
	} else {
		result["note"] = "autoMatch found no matches for the unbound tokens; bind them by name with bindings, or leave them at the library defaults."
	}
}
