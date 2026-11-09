package editor

// design_system_consumers.go makes token renames and removals project-wide:
// the designs of a project that import a design system have their bindings to
// a renamed token rewritten, and the ones that still bind a removed token are
// reported. Each rewritten design is opened in the editor and changed in one
// undoable edit; it is saved like any other edit to an open design.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"penpoc/internal/pen"
	"penpoc/internal/projects"
)

// systemConsumer is a project design that imports a design system.
type systemConsumer struct {
	path    string
	aliases []string      // the names it imports the system under
	doc     *pen.Document // the open design, else a read-only parse of its file
}

// tokenUse is how many places in one design bind a token.
type tokenUse struct {
	Token     string `json:"token,omitempty"`
	FilePath  string `json:"filePath"`
	Nodes     int    `json:"nodes"`
	Variables int    `json:"variables,omitempty"`
}

// tokenRename is a token renamed in a design system.
type tokenRename struct{ from, to string }

// consumerFailure is a consumer that could not be rewritten.
type consumerFailure struct {
	FilePath string `json:"filePath"`
	Error    string `json:"error"`
}

// designName is how a design is named to the user.
func designName(path string) string { return strings.TrimSuffix(filepath.Base(path), ".pen") }

// designDoc is the open design's document, or a read-only parse of its file.
func (h *toolHost) designDoc(path string) (*pen.Document, error) {
	if key := h.sessionKey(path); key != "" {
		return h.sessions[key].doc, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return pen.Parse(f, filepath.Dir(path))
}

// systemConsumers lists the designs in the system's project that import it
// under any alias. A system outside every project has none.
func (h *toolHost) systemConsumers(systemPath string) ([]systemConsumer, error) {
	registered, err := h.registeredProjects()
	if err != nil {
		return nil, err
	}
	project := projectForDocument(registered, systemPath)
	if project == nil {
		return nil, nil
	}
	found, err := projects.DiscoverDesigns(*project)
	if err != nil {
		return nil, err
	}
	var consumers []systemConsumer
	for _, design := range found {
		if design.Err != nil || canonicalDocumentPath(design.Path) == canonicalDocumentPath(systemPath) {
			continue
		}
		doc, err := h.designDoc(design.Path)
		if err != nil {
			continue
		}
		if aliases := doc.ImportAliases(systemPath); len(aliases) > 0 {
			consumers = append(consumers, systemConsumer{path: design.Path, aliases: aliases, doc: doc})
		}
	}
	return consumers, nil
}

func (c systemConsumer) uses(token string) pen.QualifiedUse {
	var total pen.QualifiedUse
	for _, alias := range c.aliases {
		use := c.doc.QualifiedUses(alias, token)
		total.Nodes += use.Nodes
		total.Variables += use.Variables
	}
	return total
}

// tokenUses lists the consumers that bind the token.
func tokenUses(consumers []systemConsumer, token string) []tokenUse {
	var out []tokenUse
	for _, c := range consumers {
		if use := c.uses(token); use.Total() > 0 {
			out = append(out, tokenUse{FilePath: c.path, Nodes: use.Nodes, Variables: use.Variables})
		}
	}
	return out
}

// collapseRenames merges chained renames (a to b, then b to c) into one from
// the original name, which is what the consumers still bind.
func collapseRenames(renames []tokenRename) []tokenRename {
	var out []tokenRename
	for _, r := range renames {
		merged := false
		for i := range out {
			if out[i].to == r.from {
				out[i].to, merged = r.to, true
				break
			}
		}
		if !merged {
			out = append(out, r)
		}
	}
	kept := out[:0]
	for _, r := range out {
		if r.from != r.to {
			kept = append(kept, r)
		}
	}
	return kept
}

// renameInConsumers rewrites the renamed tokens' bindings in every consumer
// that uses them. Each such design is opened in the editor if it is closed and
// changed in one undoable edit, within the agent turn's edit when there is one.
func (h *toolHost) renameInConsumers(turn *agentTurn, consumers []systemConsumer, renames []tokenRename) ([]tokenUse, []consumerFailure) {
	renames = collapseRenames(renames)
	label := "Rename tokens"
	if len(renames) == 1 {
		label = fmt.Sprintf("Rename $%s to $%s", renames[0].from, renames[0].to)
	}
	var changed []tokenUse
	var failed []consumerFailure
	for i := range consumers {
		c := &consumers[i]
		var total pen.QualifiedUse
		for _, r := range renames {
			use := c.uses(r.from)
			total.Nodes += use.Nodes
			total.Variables += use.Variables
		}
		if total.Total() == 0 {
			continue
		}
		s, err := h.pickOrOpen(turn, c.path)
		if err != nil {
			failed = append(failed, consumerFailure{c.path, err.Error()})
			continue
		}
		apply := func() (any, error) {
			return nil, s.ws.Edit(label, func(d *pen.Document) error {
				for _, r := range renames {
					for _, alias := range c.aliases {
						d.RenameQualifiedRefs(alias, r.from, r.to)
					}
				}
				return nil
			})
		}
		if turn != nil {
			_, err = h.editInTurn(turn, h.sessionKey(c.path), s, apply)
		} else {
			_, err = apply()
		}
		if err != nil {
			failed = append(failed, consumerFailure{c.path, err.Error()})
			continue
		}
		s.refresh()
		c.doc = s.doc
		changed = append(changed, tokenUse{FilePath: c.path, Nodes: total.Nodes, Variables: total.Variables})
	}
	return changed, failed
}
