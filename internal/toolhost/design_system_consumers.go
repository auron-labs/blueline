package toolhost

// design_system_consumers.go makes token and mode renames and removals
// project-wide: the designs of a project that import a design system have their
// bindings to a renamed token or mode rewritten, and the ones that still bind a
// removed one are reported. Each rewritten design is opened in the editor and
// changed in one undoable edit; it is saved like any other edit to an open
// design.

import (
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"blueline/internal/libraries"
	"blueline/internal/projects"
	"fmt"
	"os"
	"path/filepath"
)

// SystemConsumer is a design, or a vendored component library, that imports a
// design system.
type SystemConsumer struct {
	path    string
	aliases []string      // the names it imports the system under
	doc     *ble.Document // the open design, else a read-only parse of its file
	// vendored marks a component library copy bound to the system. It is not
	// a design and is never opened or renamed in; see renameInConsumers.
	vendored bool
}

// TokenUse counts the layers and variables of one consumer that bind a token.
type TokenUse struct {
	Token     string `json:"token,omitempty"`
	FilePath  string `json:"filePath"`
	Nodes     int    `json:"nodes"`
	Variables int    `json:"variables,omitempty"`
}

// TokenRename is a design system token renamed From one name To another.
type TokenRename struct{ From, To string }

// ConsumerFailure is a consumer that could not be updated, and why.
type ConsumerFailure struct {
	FilePath string `json:"filePath"`
	Error    string `json:"error"`
}

func (h *Host) designDoc(path string) (*ble.Document, error) {
	if key := h.sessionKey(path); key != "" {
		return h.sessions[key].Doc, nil
	}
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("read design: %w", err)
	}
	defer func() { _ = f.Close() }()
	return ble.Parse(f, filepath.Dir(path))
}

// SystemConsumers lists the designs in the system's project that import it
// under any alias. A system outside every project has none.
func (h *Host) SystemConsumers(systemPath string) ([]SystemConsumer, error) {
	registered, err := h.env.RegisteredProjects()
	if err != nil {
		return nil, err
	}
	project := projects.ForDocument(registered, systemPath)
	if project == nil {
		return nil, nil
	}
	found, err := projects.DiscoverDesigns(*project)
	if err != nil {
		return nil, err
	}
	var consumers []SystemConsumer
	for _, design := range found {
		if design.Err != nil || docpath.Canonical(design.Path) == docpath.Canonical(systemPath) {
			continue
		}
		doc, err := h.designDoc(design.Path)
		if err != nil {
			continue
		}
		if aliases := doc.ImportAliases(systemPath); len(aliases) > 0 {
			consumers = append(consumers, SystemConsumer{path: design.Path, aliases: aliases, doc: doc})
		}
	}
	vendored, err := libraries.DiscoverVendored(*project)
	if err != nil {
		return nil, err
	}
	for _, lib := range vendored {
		if lib.Err != nil {
			continue
		}
		doc, err := h.designDoc(lib.Path)
		if err != nil {
			continue
		}
		if aliases := doc.ImportAliases(systemPath); len(aliases) > 0 {
			consumers = append(consumers, SystemConsumer{path: lib.Path, aliases: aliases, doc: doc, vendored: true})
		}
	}
	return consumers, nil
}

func (c SystemConsumer) uses(token string) ble.QualifiedUse {
	var total ble.QualifiedUse
	for _, alias := range c.aliases {
		use := c.doc.QualifiedUses(alias, token)
		total.Nodes += use.Nodes
		total.Variables += use.Variables
	}
	return total
}

// TokenUses lists the consumers that bind token, with how often each does.
func TokenUses(consumers []SystemConsumer, token string) []TokenUse {
	var out []TokenUse
	for _, c := range consumers {
		if use := c.uses(token); use.Total() > 0 {
			out = append(out, TokenUse{FilePath: c.path, Nodes: use.Nodes, Variables: use.Variables})
		}
	}
	return out
}

// collapseRenames merges chained renames (a to b, then b to c) into one from
// the original name, which is what the consumers still bind.
func collapseRenames(renames []TokenRename) []TokenRename {
	var out []TokenRename
	for _, r := range renames {
		merged := false
		for i := range out {
			if out[i].To == r.From {
				out[i].To, merged = r.To, true
				break
			}
		}
		if !merged {
			out = append(out, r)
		}
	}
	kept := out[:0]
	for _, r := range out {
		if r.From != r.To {
			kept = append(kept, r)
		}
	}
	return kept
}

// RenameInConsumers rewrites the renamed tokens' bindings in every consumer
// that uses them, for a person's edit rather than an agent's. Each such design
// is opened in the editor if it is closed and changed in one undoable edit.
func (h *Host) RenameInConsumers(consumers []SystemConsumer, renames []TokenRename) ([]TokenUse, []ConsumerFailure) {
	return (&toolCall{Host: h}).renameInConsumers(consumers, renames)
}

// renameInConsumers rewrites the renamed tokens' bindings in every consumer
// that uses them. Each such design is opened in the editor if it is closed and
// changed in one undoable edit, within the agent turn's edit when there is one.
func (c *toolCall) renameInConsumers(consumers []SystemConsumer, renames []TokenRename) ([]TokenUse, []ConsumerFailure) {
	renames = collapseRenames(renames)
	label := "Rename tokens"
	if len(renames) == 1 {
		label = fmt.Sprintf("Rename $%s to $%s", renames[0].From, renames[0].To)
	}
	var changed []TokenUse
	var failed []ConsumerFailure
	for i := range consumers {
		consumer := &consumers[i]
		if consumer.vendored {
			// A bound library keeps the old name: the design system retains it
			// as an alias of the new one, so it still resolves, and the file
			// stays correct if the rename is undone or never saved.
			continue
		}
		var total ble.QualifiedUse
		for _, r := range renames {
			use := consumer.uses(r.From)
			total.Nodes += use.Nodes
			total.Variables += use.Variables
		}
		if total.Total() == 0 {
			continue
		}
		err := c.editConsumer(consumer, label, func(d *ble.Document) error {
			for _, r := range renames {
				for _, alias := range consumer.aliases {
					d.RenameQualifiedRefs(alias, r.From, r.To)
				}
			}
			return nil
		})
		if err != nil {
			failed = append(failed, ConsumerFailure{consumer.path, err.Error()})
			continue
		}
		changed = append(changed, TokenUse{FilePath: consumer.path, Nodes: total.Nodes, Variables: total.Variables})
	}
	return changed, failed
}

// editConsumer opens the consumer in the editor if it is closed and changes it
// in one undoable edit.
func (c *toolCall) editConsumer(consumer *SystemConsumer, label string, mutate func(*ble.Document) error) error {
	s, err := c.pickOrOpen(c.turn, consumer.path)
	if err != nil {
		return err
	}
	_, err = c.edit(c.sessionKey(consumer.path), s, func() (any, error) { return nil, s.WS.Edit(label, mutate) })
	if err != nil {
		return err
	}
	consumer.doc = s.Doc
	return nil
}

// ThemeUses lists the designs that name the mode of axis, or with an empty mode
// the axis at all.
func ThemeUses(consumers []SystemConsumer, axis, mode string) []string {
	var out []string
	for _, c := range consumers {
		if !c.vendored && c.doc.UsesTheme(axis, mode) {
			out = append(out, c.path)
		}
	}
	return out
}

// RenameThemeInConsumers renames the mode of axis to target, or with an empty
// mode the axis, in every design that names it, each in one undoable edit. It
// returns the designs changed.
func (h *Host) RenameThemeInConsumers(consumers []SystemConsumer, axis, mode, target string) ([]string, []ConsumerFailure) {
	call := &toolCall{Host: h}
	var changed []string
	var failed []ConsumerFailure
	for i := range consumers {
		consumer := &consumers[i]
		if consumer.vendored || !consumer.doc.UsesTheme(axis, mode) {
			continue
		}
		label, rename := "Rename mode "+mode+" to "+target, func(d *ble.Document) error { return d.RenameThemeMode(axis, mode, target) }
		if mode == "" {
			label, rename = "Rename mode axis "+axis+" to "+target, func(d *ble.Document) error { return d.RenameThemeAxis(axis, target) }
		}
		if err := call.editConsumer(consumer, label, rename); err != nil {
			failed = append(failed, ConsumerFailure{consumer.path, err.Error()})
			continue
		}
		changed = append(changed, consumer.path)
	}
	return changed, failed
}
