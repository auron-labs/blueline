package toolhost

// implementation_tools.go implements the tools of implementation tracking,
// which a project opts into: they record that a design node was implemented
// in code and report whether the design or the code changed since.

import (
	"blueline/internal/ble"
	"blueline/internal/docpath"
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

// codeRootOf is the folder a tracking tool reads the project's code in: the
// client's checkout, unless the call acts on another project than the one the
// client was started in.
func (c *toolCall) codeRootOf(project projects.Project) string {
	if c.codeRoot != "" && docpath.Canonical(c.root) == docpath.Canonical(project.Path) {
		return c.codeRoot
	}
	return project.Path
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
	doc      *ble.Document
	nodeID   string
	nodeName string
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
	name, err := implementation.LinkName(doc, p.NodeID)
	if err != nil {
		return linkTarget{}, fmt.Errorf("%s: %w", tool, err)
	}
	return linkTarget{project, design, p.FilePath, doc, p.NodeID, name}, nil
}

func (c *toolCall) markImplemented() (any, error) {
	const name = "mark_implemented"
	args, err := decode[struct {
		FilePath  string                 `json:"filePath"`
		NodeID    string                 `json:"nodeId"`
		CodePaths []string               `json:"codePaths"`
		Items     []implementation.Entry `json:"items"`
	}](c, invalidPayload(name))
	if err != nil {
		return nil, err
	}
	if len(args.Items) > 0 {
		return c.markImplementedItems(name, args.FilePath, args.NodeID != "" || len(args.CodePaths) > 0, args.Items)
	}
	target, err := c.linkTarget(name)
	if err != nil {
		return nil, err
	}
	var link implementation.Link
	if target.nodeID == implementation.TokensNode {
		link, err = implementation.MarkTokens(target.project.Path, c.codeRootOf(target.project), target.design, target.doc, args.CodePaths)
	} else {
		link, err = implementation.Mark(target.project.Path, c.codeRootOf(target.project), target.design, target.doc.FindLocal(target.nodeID), args.CodePaths)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	code := make([]string, len(link.Code))
	for i, f := range link.Code {
		code[i] = f.Path
	}
	return map[string]any{
		"filePath": target.filePath, "nodeId": target.nodeID, "nodeName": target.nodeName,
		"code": code, "stampedAt": link.StampedAt,
	}, nil
}

// markImplementedItems stamps several nodes of one design, all or none.
func (c *toolCall) markImplementedItems(name, filePath string, alsoSingle bool, items []implementation.Entry) (any, error) {
	if filePath == "" {
		return nil, fmt.Errorf("%s: filePath required", name)
	}
	if alsoSingle {
		return nil, fmt.Errorf("%s: give either items or nodeId and codePaths, not both", name)
	}
	project, err := c.project(c.turn, c.root)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	design, doc, err := c.trackedDesign(project, filePath)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if err := implementation.MarkAll(project.Path, c.codeRootOf(project), design, doc, items); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return map[string]any{"ok": true, "filePath": filePath, "marked": len(items)}, nil
}

func (c *toolCall) unlinkImplementation() (any, error) {
	const name = "unlink_implementation"
	target, err := c.linkTarget(name)
	if err != nil {
		return nil, err
	}
	removed, err := implementation.Unlink(target.project.Path, target.design, target.nodeID)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if !removed {
		return nil, fmt.Errorf("%s: node %q has no implementation link", name, target.nodeID)
	}
	return map[string]any{"ok": true, "filePath": target.filePath, "nodeId": target.nodeID}, nil
}

func (c *toolCall) ignoreImplementation() (any, error) {
	const name = "ignore_implementation"
	args, err := decode[struct {
		CodePath string `json:"codePath"`
		FilePath string `json:"filePath"`
		NodeID   string `json:"nodeId"`
		Ignored  *bool  `json:"ignored"`
	}](c, invalidPayload(name))
	if err != nil {
		return nil, err
	}
	if args.Ignored == nil || (args.CodePath == "") == (args.FilePath == "" && args.NodeID == "") {
		return nil, fmt.Errorf("%s: ignored and either codePath or filePath and nodeId required", name)
	}
	project, err := c.project(c.turn, c.root)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if args.CodePath != "" {
		if err := implementation.SetCodeIgnored(project.Path, c.codeRootOf(project), args.CodePath, *args.Ignored); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		return map[string]any{"ok": true, "codePath": args.CodePath, "ignored": *args.Ignored}, nil
	}
	if args.FilePath == "" || args.NodeID == "" {
		return nil, fmt.Errorf("%s: filePath and nodeId required", name)
	}
	// A node deleted from its design can still be tracked again, so only
	// ignoring needs it to be a screen or component that exists.
	design, err := implementation.DesignRel(project.Path, args.FilePath)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if *args.Ignored {
		target, err := c.linkTarget(name)
		if err != nil {
			return nil, err
		}
		design = target.design
	}
	if err := implementation.SetNodeIgnored(project.Path, design, args.NodeID, *args.Ignored); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return map[string]any{"ok": true, "filePath": args.FilePath, "nodeId": args.NodeID, "ignored": *args.Ignored}, nil
}

func (c *toolCall) implementationStatus() (any, error) {
	const name = "get_implementation_status"
	project, err := c.project(c.turn, c.root)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	only := ""
	if c.filePath != "" {
		if only, _, err = c.trackedDesign(project, c.filePath); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	report, err := implementation.Report(project.Path, c.codeRootOf(project), only, func(design string) (*ble.Document, error) {
		return c.designDocument(project, design)
	})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return report, nil
}
