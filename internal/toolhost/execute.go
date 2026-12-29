package toolhost

// execute.go: the execute tool, which runs a JavaScript snippet against a design.

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// executeLabel is the undo step label of an execute call: its `description`,
// which the contract defines as the label of the call.
func executeLabel(payload json.RawMessage) string {
	var p struct {
		Description string `json:"description"`
	}
	if json.Unmarshal(payload, &p) == nil {
		if label := strings.TrimSpace(p.Description); label != "" {
			return label
		}
	}
	return "MCP execute"
}

// executeTool runs the call's snippet in the design, as one step of the agent's
// turn when there is one.
func (c *toolCall) executeTool() (any, error) {
	s, err := c.pickOrOpen(c.turn, c.filePath)
	if err != nil {
		return nil, err
	}
	label := "Agent changes"
	if c.turn == nil {
		label = executeLabel(c.payload)
	}
	var written []string
	artboards := s.Doc.Artboards()
	result, err := c.edit(c.filePath, s, func() (out any, err error) {
		out, written, err = c.execute(s, label)
		return out, err
	})
	if err != nil {
		return result, err
	}
	c.recordTouched(s, written)
	c.startIconifyLoad(s)
	return c.withArtboardWarnings(withScriptErrors(result, s), s, artboards), nil
}

// recordTouched notes, for the turn's list of changes, the top-level layers
// holding the layers an execute call wrote.
func (c *toolCall) recordTouched(s *session.Session, written []string) {
	if c.turn == nil {
		return
	}
	change := c.turn.changed[s]
	if change == nil {
		return
	}
	for _, id := range topLayers(s, written) {
		if !slices.Contains(change.Screens, id) {
			change.Screens = append(change.Screens, id)
		}
	}
}

// topLayers is the top-level layers holding the layers with these ids.
func topLayers(s *session.Session, ids []string) []string {
	top := []string{}
	for _, id := range ids {
		head, _, _ := strings.Cut(id, "/") // an instance path belongs to its instance
		n := s.Doc.FindLocal(head)
		if n == nil {
			continue
		}
		for n.Parent() != nil {
			n = n.Parent()
		}
		if !slices.Contains(top, n.ID) {
			top = append(top, n.ID)
		}
	}
	return top
}

// withScriptErrors adds scriptErrors to the snippet's result when script nodes
// of the design fail to run, so the agent sees them even though the snippet
// itself succeeded. A result that is not an object is returned as {result, scriptErrors}.
func withScriptErrors(result any, s *session.Session) any {
	var failed []map[string]any
	for _, run := range s.ScriptRuns() {
		if run.Run.Err != nil {
			failed = append(failed, map[string]any{"nodeId": run.Node.ID, "scriptUri": run.Node.Str("scriptUri"), "error": run.Run.Err.Error()})
		}
	}
	if failed == nil {
		return result
	}
	if m, ok := result.(map[string]any); ok {
		m["scriptErrors"] = failed
		return m
	}
	return map[string]any{"result": result, "scriptErrors": failed}
}

// execute resolves an execute call's snippet from `input`, or from `edits`
// applied to the failed snippet stored under `editId`, and runs it. A failure
// keeps the snippet under an editId, named in the error, so the agent can
// patch it instead of resending it. written is the ids of the layers the
// snippet wrote.
func (c *toolCall) execute(s *session.Session, label string) (out any, written []string, err error) {
	p, err := decode[struct {
		Input     string `json:"input"`
		InputFile string `json:"inputFile"`
		EditID    string `json:"editId"`
		Edits     []struct {
			Find    string `json:"find"`
			Replace string `json:"replace"`
			All     bool   `json:"all"`
		} `json:"edits"`
	}](c, invalidPayload("execute"))
	if err != nil {
		return nil, nil, err
	}
	snippet, editID := p.Input, p.EditID
	switch {
	case p.Input != "" && p.InputFile != "":
		return nil, nil, errors.New("execute: input and inputFile must not both be sent; send one")
	case editID != "" && p.InputFile != "":
		return nil, nil, errors.New("execute: editId must not be sent with inputFile; send inputFile alone, or edits with editId")
	case editID != "" && p.Input != "":
		return nil, nil, errors.New("execute: editId must not be sent with input; send input alone, or edits with editId")
	case len(p.Edits) > 0 && editID == "":
		return nil, nil, errors.New("execute: edits requires the editId printed by the failed execute call")
	case editID != "":
		if len(p.Edits) == 0 {
			return nil, nil, errors.New("execute: editId requires edits")
		}
		failed, ok := c.failedSnippets[editID]
		if !ok {
			return nil, nil, fmt.Errorf("execute: unknown editId %q; it must come from a failed execute call", editID)
		}
		snippet = failed
		for i, e := range p.Edits {
			if e.Find == "" {
				return nil, nil, fmt.Errorf("execute: edits[%d].find is empty", i)
			}
			n := strings.Count(snippet, e.Find)
			if n == 0 {
				return nil, nil, fmt.Errorf("execute: edits[%d].find %q does not match the snippet", i, e.Find)
			}
			if n > 1 && !e.All {
				return nil, nil, fmt.Errorf("execute: edits[%d].find %q matches %d times; make it unique or set all", i, e.Find, n)
			}
			snippet = strings.ReplaceAll(snippet, e.Find, e.Replace)
		}
	case p.InputFile != "":
		if snippet, err = readSnippetFile(p.InputFile); err != nil {
			return nil, nil, err
		}
	case p.Input == "":
		return nil, nil, errors.New("execute: input or inputFile required")
	}
	out, written, err = runSnippet(s, snippet, label, c.helpers[c.clientID]...)
	if err == nil {
		delete(c.failedSnippets, editID)
		return out, written, nil
	}
	if editID == "" {
		c.editSeq++
		editID = fmt.Sprintf("edit-%d", c.editSeq)
	}
	if c.failedSnippets == nil {
		c.failedSnippets = make(map[string]string)
	}
	c.failedSnippets[editID] = snippet
	return nil, nil, &SnippetError{Err: err, EditID: editID}
}

// readSnippetFile reads the snippet of an execute call's inputFile.
func readSnippetFile(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("execute: inputFile %q must be an absolute path", path)
	}
	data, err := os.ReadFile(path) //nolint:gosec // G304: the agent names the snippet file; it is as trusted as the snippet itself
	if err != nil {
		return "", fmt.Errorf("execute: read inputFile: %w", err)
	}
	if len(data) == 0 {
		return "", fmt.Errorf("execute: inputFile %s is empty", path)
	}
	return string(data), nil
}

// SnippetError is a failed execute snippet. Its message tells an agent how to
// patch the snippet under EditID; Err alone suits a caller that cannot retry.
type SnippetError struct {
	Err    error
	EditID string
}

func (e *SnippetError) Error() string {
	return fmt.Sprintf("%v%s%q instead of resending input; nothing was committed", e.Err, retryHintPrefix, e.EditID)
}

const retryHintPrefix = "\n\nTo fix, retry with edits and editId "

// WithoutRetryHint drops the editId retry hint from a snippet error's message,
// for a caller whose client id does not outlive the call.
func WithoutRetryHint(msg string) string {
	trimmed, _, _ := strings.Cut(msg, retryHintPrefix)
	return trimmed
}

func (e *SnippetError) Unwrap() error { return e.Err }

// snippetTimeLimit bounds a snippet's run. Snippets run on the UI thread, so
// a runaway loop would otherwise freeze the app.
var snippetTimeLimit = 10 * time.Second

// runSnippet runs a JavaScript or TypeScript snippet against the document
// inside a Workspace transaction (undoable), with the `doc` binding installed
// by installDocHelpers. The snippet's result is its top-level `return` value
// or, without one, its last expression. written is the ids of the layers the
// snippet wrote.
func runSnippet(s *session.Session, input, label string, helpers ...helper) (out any, written []string, err error) {
	var read []string
	err = s.WS.Edit(label, func(d *ble.Document) error {
		find := d.FindLocal
		complete := newSpecCompleter(d)
		doc := map[string]any{
			"find": func(id string) (any, error) {
				n := find(id)
				if n == nil {
					return nil, nil //nolint:nilnil // a missing node reads as null
				}
				return plainJS(n)
			},
			"create": func(args ...any) (string, error) {
				n, err := createFromCall(complete, find, args)
				if err != nil {
					return "", err
				}
				written = append(written, n.ID)
				return n.ID, nil
			},
			// set(id, key, value, {breakpoint}) overrides the property at a
			// breakpoint instead; a null value removes the override.
			"set": func(id, key string, v any, opts ...map[string]any) (bool, error) {
				breakpoint, err := breakpointOption(opts)
				if err != nil {
					return false, fmt.Errorf("doc.set: %w", err)
				}
				if v != nil || breakpoint == "" {
					if err := propError(key, v); err != nil {
						return false, err
					}
				}
				if breakpoint != "" {
					if err := d.SetBreakpointOverride(id, breakpoint, key, v); err != nil {
						return false, err
					}
					written = append(written, id)
					return true, nil
				}
				switch key {
				case "id", "type", "children":
					return false, fmt.Errorf("doc.set cannot change %q: give a node its id and type when you create it, and change children with doc.create, doc.reparent and doc.remove", key)
				case "textStyle":
					return false, errors.New(`doc.set cannot set "textStyle": use doc.applyTextStyle(id, name)`)
				}
				if n := find(id); n != nil {
					if desc, ok := v.(map[string]any); ok && key == "descendants" && n.Type == "ref" {
						resolved, err := complete.overrides(n, desc)
						if err != nil {
							return false, err
						}
						v = resolved
					}
					n.Set(key, v)
					written = append(written, id)
					return true, nil
				}
				return false, nil
			},
			"remove": func(id string) bool {
				if n := find(id); n != nil {
					if parent := n.Parent(); parent != nil {
						written = append(written, parent.ID)
					}
					n.Remove()
					return true
				}
				return false
			},
			// children([id]) lists a node's direct children, or the top-level
			// layers without an id; nodes() lists every node, flattened.
			"children": func(id ...any) ([]string, error) {
				nodes := d.Children
				if len(id) > 0 && id[0] != nil {
					key, ok := id[0].(string)
					if !ok {
						return nil, errors.New("doc.children: id must be a node id or null")
					}
					n := find(key)
					if n == nil {
						return nil, fmt.Errorf("no node %q", key)
					}
					read = append(read, key)
					nodes = n.Children()
				}
				ids := make([]string, len(nodes))
				for i, n := range nodes {
					ids[i] = n.ID
				}
				return ids, nil
			},
			"nodes": func() []string {
				ids := []string{}
				d.EachNode(func(n *ble.Node) bool { ids = append(ids, n.ID); return true })
				return ids
			},
			"variables": func() map[string]*ble.Variable {
				if d.Variables == nil {
					return map[string]*ble.Variable{}
				}
				return d.Variables
			},
		}
		installDocHelpers(doc, complete, s.Measurer(), find, func(write bool, ids ...string) {
			if write {
				written = append(written, ids...)
			} else {
				read = append(read, ids...)
			}
		})
		var err error
		out, err = runScripts(input, doc, helpers)
		if err != nil {
			return err
		}
		for _, id := range written {
			if n := find(id); n != nil {
				s.StoreFillImages(d, n)
			}
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	s.MarkAgent(false, read...)
	s.MarkAgent(true, written...)
	return map[string]any{"ok": true, "result": out}, written, nil
}
