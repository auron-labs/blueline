package toolhost

// execute.go: the execute tool, which runs a JavaScript snippet against a design.

import (
	"encoding/json"
	"errors"
	"fmt"
	"maquette/internal/mqt"
	"maquette/internal/session"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dop251/goja"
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
	return c.edit(c.filePath, s, func() (any, error) { return c.execute(s, label) })
}

// execute resolves an execute call's snippet from `input`, or from `edits`
// applied to the failed snippet stored under `editId`, and runs it. A failure
// keeps the snippet under an editId, named in the error, so the agent can
// patch it instead of resending it.
func (c *toolCall) execute(s *session.Session, label string) (any, error) {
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
		return nil, err
	}
	snippet, editID := p.Input, p.EditID
	switch {
	case p.Input != "" && p.InputFile != "":
		return nil, errors.New("execute: input and inputFile must not both be sent; send one")
	case editID != "" && p.InputFile != "":
		return nil, errors.New("execute: editId must not be sent with inputFile; send inputFile alone, or edits with editId")
	case editID != "" && p.Input != "":
		return nil, errors.New("execute: editId must not be sent with input; send input alone, or edits with editId")
	case len(p.Edits) > 0 && editID == "":
		return nil, errors.New("execute: edits requires the editId printed by the failed execute call")
	case editID != "":
		if len(p.Edits) == 0 {
			return nil, errors.New("execute: editId requires edits")
		}
		failed, ok := c.failedSnippets[editID]
		if !ok {
			return nil, fmt.Errorf("execute: unknown editId %q; it must come from a failed execute call", editID)
		}
		snippet = failed
		for i, e := range p.Edits {
			if e.Find == "" {
				return nil, fmt.Errorf("execute: edits[%d].find is empty", i)
			}
			n := strings.Count(snippet, e.Find)
			if n == 0 {
				return nil, fmt.Errorf("execute: edits[%d].find %q does not match the snippet", i, e.Find)
			}
			if n > 1 && !e.All {
				return nil, fmt.Errorf("execute: edits[%d].find %q matches %d times; make it unique or set all", i, e.Find, n)
			}
			snippet = strings.ReplaceAll(snippet, e.Find, e.Replace)
		}
	case p.InputFile != "":
		if snippet, err = readSnippetFile(p.InputFile); err != nil {
			return nil, err
		}
	case p.Input == "":
		return nil, errors.New("execute: input or inputFile required")
	}
	out, err := runSnippet(s, snippet, label, c.clientHelpers()...)
	if err == nil {
		delete(c.failedSnippets, editID)
		return out, nil
	}
	if editID == "" {
		c.editSeq++
		editID = fmt.Sprintf("edit-%d", c.editSeq)
	}
	if c.failedSnippets == nil {
		c.failedSnippets = make(map[string]string)
	}
	c.failedSnippets[editID] = snippet
	return nil, &SnippetError{Err: err, EditID: editID}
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
	return fmt.Sprintf("%v\n\nTo fix, retry with edits and editId %q instead of resending input; nothing was committed", e.Err, e.EditID)
}

func (e *SnippetError) Unwrap() error { return e.Err }

// runSnippet runs a JavaScript snippet against the document inside a
// Workspace transaction (undoable), with the `doc` binding installed by
// installDocHelpers. The snippet's
// result is its top-level `return` value or, without one, its last expression.
// snippetTimeLimit bounds a snippet's run. Snippets run on the UI thread, so
// a runaway loop would otherwise freeze the app.
var snippetTimeLimit = 10 * time.Second

func runSnippet(s *session.Session, input, label string, helpers ...helper) (any, error) {
	var out any
	var read, written []string
	err := s.WS.Edit(label, func(d *mqt.Document) error {
		vm := goja.New()
		find := d.FindLocal
		doc := map[string]any{
			"find": func(id string) (any, error) {
				n := find(id)
				if n == nil {
					return goja.Null(), nil
				}
				return plainJS(n)
			},
			"create": func(call goja.FunctionCall) goja.Value {
				n, err := createFromCall(d, find, call.Arguments)
				if err != nil {
					panic(vm.NewGoError(err))
				}
				written = append(written, n.ID)
				return vm.ToValue(n.ID)
			},
			"set": func(id, key string, v any) (bool, error) {
				if err := propError(key, v); err != nil {
					return false, err
				}
				switch key {
				case "id", "type", "children":
					return false, fmt.Errorf("doc.set cannot change %q: give a node its id and type when you create it, and change children with doc.create, doc.reparent and doc.remove", key)
				case "textStyle":
					return false, errors.New(`doc.set cannot set "textStyle": use doc.applyTextStyle(id, name)`)
				}
				if n := find(id); n != nil {
					if desc, ok := v.(map[string]any); ok && key == "descendants" && n.Type == "ref" {
						resolved, err := newSpecCompleter(d).overrides(n, desc)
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
					nodes = n.Children
				}
				ids := make([]string, len(nodes))
				for i, n := range nodes {
					ids[i] = n.ID
				}
				return ids, nil
			},
			"nodes": func() []string {
				ids := []string{}
				d.EachNode(func(n *mqt.Node) bool { ids = append(ids, n.ID); return true })
				return ids
			},
			"variables": func() map[string]*mqt.Variable { return d.Variables },
		}
		installDocHelpers(doc, d, s.Measurer(), find, func(write bool, ids ...string) {
			if write {
				written = append(written, ids...)
			} else {
				read = append(read, ids...)
			}
		})
		if err := vm.Set("doc", doc); err != nil {
			return fmt.Errorf("install doc: %w", err)
		}
		prog, err := compileSnippet(input)
		if err != nil {
			return err
		}
		timer := time.AfterFunc(snippetTimeLimit, func() {
			vm.Interrupt(fmt.Sprintf("snippet stopped after %s; no changes applied", snippetTimeLimit))
		})
		defer timer.Stop()
		for _, h := range helpers {
			if _, err := vm.RunString(h.source); err != nil {
				return fmt.Errorf("helper %q: %w", h.name, snippetFailure(err))
			}
		}
		v, err := vm.RunProgram(prog)
		if err != nil {
			return snippetFailure(err)
		}
		out = v.Export()
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.MarkAgent(false, read...)
	s.MarkAgent(true, written...)
	return map[string]any{"ok": true, "result": out}, nil
}

// snippetFailure words an exception a snippet threw as its message and the
// snippet line that threw it. goja's own wording names the innermost frame,
// which for a doc helper is the Go function ("GoError: ... at
// maquette/internal/toolhost.runSnippet.func1.2 (native)") rather than the line
// to fix.
func snippetFailure(err error) error {
	ex, ok := errors.AsType[*goja.Exception](err)
	if !ok {
		return err
	}
	where := ""
	for _, frame := range ex.Stack() {
		if frame.SrcName() != "<native>" {
			p := frame.Position()
			where = fmt.Sprintf(" (line %d, column %d)", p.Line, p.Column)
			break
		}
	}
	if cause := ex.Unwrap(); cause != nil {
		return fmt.Errorf("%w%s", cause, where)
	}
	return fmt.Errorf("%s%s", ex.Value(), where)
}

// compileSnippet compiles a snippet as a script, so its last expression is
// the result. Only a script that does not compile is retried inside a function
// body, where a top-level `return` is legal. Compiling first (rather than
// RunString) avoids goja doubling the "SyntaxError:" prefix on syntax errors.
func compileSnippet(src string) (*goja.Program, error) {
	prog, err := goja.Compile("", src, false)
	if err == nil {
		return prog, nil
	}
	if wrapped, werr := goja.Compile("", "(function(){"+src+"\n})()", false); werr == nil {
		return wrapped, nil
	}
	return nil, err //nolint:wrapcheck // the agent reads the syntax error as goja words it, starting "SyntaxError:"
}
