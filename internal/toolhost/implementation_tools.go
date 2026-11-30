package toolhost

// implementation_tools.go implements the tools of implementation tracking,
// which a project opts into: they record that a design node was implemented
// in code and report whether the design or the code changed since.

import (
	"blueline/internal/ble"
	"blueline/internal/implementation"
	"blueline/internal/projects"
	"fmt"
)

// requireTracking refuses a tracking tool in a project that has not turned
// tracking on.
func (c *toolCall) requireTracking(name string) error {
	project, err := c.project(c.turn, c.root)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if !implementation.Enabled(project.Path) {
		return fmt.Errorf("%s: implementation tracking is off for this project; turn on \"Track implementation\" in the project's settings on the Blueline dashboard", name)
	}
	return nil
}

// trackedDesign is a design of the project a tracking tool acts on: its name
// as links record it, and its open session's document, else its file's.
func (c *toolCall) trackedDesign(project projects.Project, filePath string) (design string, doc *ble.Document, err error) {
	if design, err = implementation.DesignRel(project.Path, filePath); err != nil {
		return "", nil, err
	}
	doc, err = c.designDocument(project, design)
	if err == nil && doc == nil {
		err = fmt.Errorf("design not found: %s", filePath)
	}
	return design, doc, err
}

// designDocument returns the document of a design of the project, nil when it
// no longer exists. An open design counts with its unsaved edits.
func (c *toolCall) designDocument(project projects.Project, design string) (*ble.Document, error) {
	path := implementation.DesignPath(project.Path, design)
	if key := c.sessionKey(path); key != "" {
		return c.sessions[key].Doc, nil
	}
	return implementation.LoadDesign(project.Path, design)
}

// linkTarget is the node of a tracking tool's filePath and nodeId.
type linkTarget struct {
	project  projects.Project
	design   string // as links record it
	filePath string
	node     *ble.Node
}

func (c *toolCall) linkTarget(tool string) (linkTarget, error) {
	p, err := decode[struct {
		FilePath string `json:"filePath"`
		NodeID   string `json:"nodeId"`
	}](c, invalidPayload(tool))
	if err != nil {
		return linkTarget{}, err
	}
	if p.FilePath == "" || p.NodeID == "" {
		return linkTarget{}, fmt.Errorf("%s: filePath and nodeId required", tool)
	}
	project, err := c.project(c.turn, c.root)
	if err != nil {
		return linkTarget{}, fmt.Errorf("%s: %w", tool, err)
	}
	design, doc, err := c.trackedDesign(project, p.FilePath)
	if err != nil {
		return linkTarget{}, fmt.Errorf("%s: %w", tool, err)
	}
	node, err := implementation.Linkable(doc, p.NodeID)
	if err != nil {
		return linkTarget{}, fmt.Errorf("%s: %w", tool, err)
	}
	return linkTarget{project, design, p.FilePath, node}, nil
}

func (c *toolCall) markImplemented() (any, error) {
	const name = "mark_implemented"
	target, err := c.linkTarget(name)
	if err != nil {
		return nil, err
	}
	args, err := decode[struct {
		CodePaths []string `json:"codePaths"`
	}](c, invalidPayload(name))
	if err != nil {
		return nil, err
	}
	link, err := implementation.Mark(target.project.Path, target.design, target.node, args.CodePaths)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	code := make([]string, len(link.Code))
	for i, f := range link.Code {
		code[i] = f.Path
	}
	return map[string]any{
		"filePath": target.filePath, "nodeId": target.node.ID, "nodeName": target.node.Name(),
		"code": code, "stampedAt": link.StampedAt,
	}, nil
}

func (c *toolCall) unlinkImplementation() (any, error) {
	const name = "unlink_implementation"
	target, err := c.linkTarget(name)
	if err != nil {
		return nil, err
	}
	removed, err := implementation.Unlink(target.project.Path, target.design, target.node.ID)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if !removed {
		return nil, fmt.Errorf("%s: node %q has no implementation link", name, target.node.ID)
	}
	return map[string]any{"ok": true, "filePath": target.filePath, "nodeId": target.node.ID}, nil
}

func (c *toolCall) implementationStatus() (any, error) {
	const name = "get_implementation_status"
	project, err := c.project(c.turn, c.root)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	file, err := implementation.Load(project.Path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	links, result := file.Links, map[string]any{}
	if c.filePath != "" {
		design, doc, err := c.trackedDesign(project, c.filePath)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		links = file.ForDesign(design)
		linked := map[string]bool{}
		for _, l := range links {
			linked[l.Node] = true
		}
		unlinked := []map[string]any{}
		for _, n := range implementation.LinkableNodes(doc) {
			if !linked[n.ID] {
				unlinked = append(unlinked, map[string]any{"id": n.ID, "name": n.Name()})
			}
		}
		result["unlinked"] = unlinked
	}
	entries := []map[string]any{}
	docs := map[string]*ble.Document{}
	for _, l := range links {
		entry := map[string]any{
			"filePath": implementation.DesignPath(project.Path, l.Design), "nodeId": l.Node, "stampedAt": l.StampedAt,
		}
		doc, loaded := docs[l.Design]
		if !loaded {
			if doc, err = c.designDocument(project, l.Design); err != nil {
				entry["error"] = err.Error()
				entries = append(entries, entry)
				continue
			}
			docs[l.Design] = doc
		}
		check, err := l.Check(project.Path, doc)
		if err != nil {
			entry["error"] = err.Error()
			entries = append(entries, entry)
			continue
		}
		entry["status"], entry["code"] = check.Status, check.Code
		if detail := l.Detail(project.Path, doc, check); detail.Code != nil || detail.Design != nil {
			entry["detail"] = detail
		}
		if doc != nil {
			if n := doc.FindLocal(l.Node); n != nil {
				entry["nodeName"] = n.Name()
			}
		}
		entries = append(entries, entry)
	}
	result["links"] = entries
	return result, nil
}
