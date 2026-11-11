package tools

// execute.go: the execute tool, which runs a JavaScript snippet against a design.

import (
	"encoding/json"
	"errors"
	"fmt"
	"maquette/internal/mqt"
	"maquette/internal/session"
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
		Input  string `json:"input"`
		EditID string `json:"editId"`
		Edits  []struct {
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
	case p.Input == "":
		return nil, errors.New("execute: input required")
	}
	out, err := runSnippet(s, snippet, label)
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
	return nil, fmt.Errorf("%w\n\nTo fix, retry with edits and editId %q instead of resending input; nothing was committed", err, editID)
}

// runSnippet runs a JavaScript snippet against the document inside a
// Workspace transaction (undoable), with the `doc` binding installed by
// installDocHelpers. The snippet's
// result is its top-level `return` value or, without one, its last expression.
// snippetTimeLimit bounds a snippet's run. Snippets run on the UI thread, so
// a runaway loop would otherwise freeze the app.
var snippetTimeLimit = 10 * time.Second

func runSnippet(s *session.Session, input, label string) (any, error) {
	var out any
	var read, written []string
	err := s.WS.Edit(label, func(d *mqt.Document) error {
		vm := goja.New()
		find := d.FindLocal
		doc := map[string]any{
			"find": func(id string) (any, error) {
				n := find(id)
				if n == nil {
					return nil, nil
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
				if n := find(id); n != nil {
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
			"children": func() []string {
				var ids []string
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
		vm.Set("doc", doc)
		prog, err := compileSnippet(input)
		if err != nil {
			return err
		}
		timer := time.AfterFunc(snippetTimeLimit, func() {
			vm.Interrupt(fmt.Sprintf("snippet stopped after %s; no changes applied", snippetTimeLimit))
		})
		defer timer.Stop()
		v, err := vm.RunProgram(prog)
		if err != nil {
			return err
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
	return nil, err
}
