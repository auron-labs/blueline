package implementation

// report.go is the whole project's implementation status: every design's links
// with what changed behind them, the screens and components with no link, and
// the interface code no link names.

import (
	"blueline/internal/ble"
	"blueline/internal/projects"
	"blueline/internal/textfmt"
	"fmt"
	"os"
	"path"
	"slices"
	"strings"
)

// LinkReport is one link with its status and code files and, when it is not
// in sync, what changed. Error is set instead when it could not be checked.
type LinkReport struct {
	Node      string      `json:"nodeId"`
	Name      string      `json:"nodeName,omitempty"`
	StampedAt string      `json:"stampedAt"`
	Status    Status      `json:"status,omitempty"`
	Code      []CodeState `json:"code,omitempty"`
	Detail    *Detail     `json:"detail,omitempty"`
	// TokenDrift is set on a tokens link whose theme files are compared by value.
	TokenDrift *TokenDrift `json:"tokenDrift,omitempty"`
	Error      string      `json:"error,omitempty"`
}

// NodeRef names a screen or component.
type NodeRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// DesignReport is one design's links and unlinked screens and components.
type DesignReport struct {
	Design   string       `json:"-"` // as links record it
	FilePath string       `json:"filePath"`
	Links    []LinkReport `json:"links"`
	Unlinked []NodeRef    `json:"unlinked"`
	Error    string       `json:"error,omitempty"` // the design could not be read
}

// Totals counts the links by status, and the unlinked screens and components.
type Totals struct {
	InSync        int `json:"in_sync"`
	DesignAhead   int `json:"design_ahead"`
	Unverified    int `json:"unverified"`
	DesignMissing int `json:"design_missing"`
	Errors        int `json:"errors"`
	Unlinked      int `json:"unlinked"`
	Undesigned    int `json:"undesigned"`
}

// NotInSync is the number of links that need attention. Unlinked screens and
// undesigned code do not count.
func (t Totals) NotInSync() int { return t.DesignAhead + t.Unverified + t.DesignMissing + t.Errors }

// ProjectReport is what the inspector, the tool and the command line show.
type ProjectReport struct {
	Totals  Totals         `json:"totals"`
	Designs []DesignReport `json:"designs"`
	// Undesigned is the interface code no link names. It is project-wide, so a
	// report for one design leaves it out.
	Undesigned []string `json:"undesigned"`
}

// Report checks every link of the project at root and lists what is not linked.
// The code is read in codeRoot, as for Mark.
// open returns a design's document, nil when it no longer exists, so a caller
// can answer with designs that hold unsaved edits. Only the named design is
// reported when only is not "". It runs git for each link that is not in sync.
func Report(root, codeRoot, only string, open func(design string) (*ble.Document, error)) (ProjectReport, error) {
	file, err := Load(root)
	if err != nil {
		return ProjectReport{}, err
	}
	if !file.Enabled {
		return ProjectReport{}, ErrNotEnabled
	}
	// Without this, a worktree that was removed reads as every file missing.
	if _, err := os.Stat(codeRoot); err != nil {
		return ProjectReport{}, fmt.Errorf("code folder: %w", err)
	}
	found, err := projects.DiscoverDesigns(projects.Project{Path: root})
	if err != nil {
		return ProjectReport{}, fmt.Errorf("list designs: %w", err)
	}
	var designs []string
	for _, d := range found {
		if rel, err := DesignRel(root, d.Path); err == nil {
			designs = append(designs, rel)
		}
	}
	// A link can name a design that is gone.
	for _, l := range file.Links {
		if !slices.Contains(designs, l.Design) {
			designs = append(designs, l.Design)
		}
	}
	report := ProjectReport{Undesigned: []string{}}
	if only == "" {
		if report.Undesigned, err = Undesigned(codeRoot, file); err != nil {
			return ProjectReport{}, err
		}
		report.Totals.Undesigned = len(report.Undesigned)
	}
	for _, design := range designs {
		if only != "" && design != only {
			continue
		}
		d := DesignReport{Design: design, FilePath: DesignPath(root, design), Links: []LinkReport{}, Unlinked: []NodeRef{}}
		doc, err := open(design)
		if err != nil {
			d.Error = err.Error()
			report.Designs = append(report.Designs, d)
			report.Totals.add(d)
			continue
		}
		for _, l := range file.ForDesign(design) {
			d.Links = append(d.Links, linkReport(root, codeRoot, l, doc))
		}
		d.Unlinked = unlinked(doc, file, design)
		if len(d.Links)+len(d.Unlinked) == 0 {
			continue
		}
		report.Designs = append(report.Designs, d)
		report.Totals.add(d)
	}
	return report, nil
}

func linkReport(root, codeRoot string, l Link, doc *ble.Document) LinkReport {
	r := LinkReport{Node: l.Node, StampedAt: l.StampedAt}
	if doc != nil && l.Node == TokensNode {
		r.Name = "Tokens"
	} else if doc != nil {
		if n := doc.FindLocal(l.Node); n != nil {
			r.Name = n.Name()
		}
	}
	check, err := l.Check(codeRoot, doc)
	if err != nil {
		r.Error = err.Error()
		return r
	}
	r.Status, r.Code, r.TokenDrift = check.Status, check.Code, check.TokenDrift
	if detail := l.Detail(root, codeRoot, doc, check); detail.Code != nil || detail.Design != nil {
		r.Detail = &detail
	}
	return r
}

// unlinked lists the screens and components of doc that design has no link for.
// Top-level text and notes are annotations, not screens.
func unlinked(doc *ble.Document, file File, design string) []NodeRef {
	refs := []NodeRef{}
	// Artwork is not a screen or component to build.
	if doc == nil || doc.Art() != nil {
		return refs
	}
	for _, n := range linkableNodes(doc) {
		annotation := n.Parent() == nil && (n.Type == "text" || n.Type == "note")
		if _, linked := file.Find(design, n.ID); !linked && !annotation && !file.ignoresNode(design, n.ID) {
			refs = append(refs, NodeRef{ID: n.ID, Name: n.Name()})
		}
	}
	return refs
}

func (t *Totals) add(d DesignReport) {
	t.Unlinked += len(d.Unlinked)
	if d.Error != "" {
		t.Errors++
	}
	for _, l := range d.Links {
		if l.Error != "" {
			t.Errors++
			continue
		}
		switch l.Status {
		case InSync:
			t.InSync++
		case DesignAhead:
			t.DesignAhead++
		case Unverified:
			t.Unverified++
		case DesignMissing:
			t.DesignMissing++
		}
	}
}

// StaleCount is the links of a design report that are not in sync, and the
// design itself when it could not be read.
func (d DesignReport) StaleCount() int {
	var t Totals
	t.add(d)
	return t.NotInSync()
}

// codeSummary names the changed code files of a check, each with its lines
// added and removed when the detail knows them: "agent.go +120 −14".
func codeSummary(check Check, detail Detail) []string {
	names := check.Changed()
	for i, p := range names {
		for _, c := range detail.Code {
			if c.Path == p {
				names[i] = fmt.Sprintf("%s +%d −%d", path.Base(p), c.Added, c.Removed)
			}
		}
	}
	return names
}

// Summary says in a few words what changed behind a link that is not in sync:
// the changed code files, or how many layers changed. It is "" when nothing
// more is known.
func (l LinkReport) Summary() string {
	var detail Detail
	if l.Detail != nil {
		detail = *l.Detail
	}
	switch l.Status {
	case Unverified:
		if d := l.TokenDrift; d != nil && len(d.Differs) > 0 {
			return fmt.Sprintf("%d %s differ from the code", d.differing(), textfmt.Plural(d.differing(), "token", "tokens"))
		}
		return strings.Join(codeSummary(Check{Status: l.Status, Code: l.Code}, detail), ", ")
	case DesignAhead:
		if d := detail.Design; d != nil {
			if l.Node == TokensNode {
				return fmt.Sprintf("%d token %s changed", d.Total, textfmt.Plural(d.Total, "value", "values"))
			}
			return fmt.Sprintf("%d %s changed", d.Total, textfmt.Plural(d.Total, "layer", "layers"))
		}
	case InSync, DesignMissing:
	}
	return ""
}

// differing is the number of tokens that differ in at least one mode.
func (d TokenDrift) differing() int {
	tokens := map[string]bool{}
	for _, x := range d.Differs {
		tokens[x.Token] = true
	}
	return len(tokens)
}
