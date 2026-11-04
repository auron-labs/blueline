package main

// script.go: linked .js script nodes (SCRIPT-01..03). A script node
// references a JS file declaring typed inputs in a /** @input */
// header; generate(ctx) runs synchronously in an isolated goja VM (no
// DOM, network or filesystem), producing derived children rendered
// inside the node. "Convert to layers" snapshots the output as
// ordinary editable nodes.

import (
	"encoding/json"
	"fmt"
	"os"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/dop251/goja"
)

// ---------- header parsing (SCRIPT-01) ----------

type scriptInput struct {
	Name string
	Type string // number|string|boolean|color
	Desc string
	Def  any
}

var inputRe = regexp.MustCompile(`@input\s+\{(\w+)\}\s+([\w-]+)\s*-?\s*([^\n*]*)`)

// parseScriptInputs extracts the /** @input {type} name - desc */
// declarations from a script header.
func parseScriptInputs(src string) []scriptInput {
	var out []scriptInput
	for _, m := range inputRe.FindAllStringSubmatch(src, -1) {
		in := scriptInput{Name: m[2], Type: m[1], Desc: strings.TrimSpace(m[3])}
		switch in.Type {
		case "number":
			in.Def = 0.0
		case "boolean":
			in.Def = false
		default:
			in.Def = ""
		}
		out = append(out, in)
	}
	return out
}

// ---------- run cache ----------

type scriptRun struct {
	key    string
	kids   []*Node
	inputs []scriptInput
	err    error
}

// scriptRunFor returns the cached run for a script node, re-running
// when the file, inputs or node size changed (SCRIPT-01 file-change
// reruns ride on mtime in the cache key).
func (d *Document) scriptRunFor(n *Node) *scriptRun {
	uri := n.Str("scriptUri")
	w, h := n.NumOr("width", 0), n.NumOr("height", 0)
	iv, _ := n.get("inputs")
	inputsRaw, _ := json.Marshal(iv)

	var src []byte
	var mt time.Time
	var size int64
	rerr := error(nil)
	path, err := d.resolveURI(uri)
	if err != nil {
		rerr = err
	} else if fi, err := os.Stat(path); err != nil {
		rerr = fmt.Errorf("script: %w", err)
	} else {
		mt, size = fi.ModTime(), fi.Size()
		src, rerr = os.ReadFile(path)
	}
	key := fmt.Sprintf("%s|%d|%d|%g|%g|%s", uri, mt.UnixNano(), size, w, h, inputsRaw)
	if d.scripts == nil {
		d.scripts = map[string]*scriptRun{}
	}
	if r := d.scripts[n.ID]; r != nil && r.key == key {
		return r
	}
	r := &scriptRun{key: key}
	if rerr != nil {
		r.err = rerr
		d.scripts[n.ID] = r
		return r
	}
	r.inputs = parseScriptInputs(string(src))
	r.kids, r.err = executeScript(d, string(src), r.inputs, n, w, h)
	d.scripts[n.ID] = r
	return r
}

// ---------- isolated execution (SCRIPT-02) ----------

const scriptTimeLimit = 300 * time.Millisecond

// executeScript runs generate(ctx) in a fresh goja VM. The VM has no
// host bindings — no DOM, network, filesystem or timers — so scripts
// are pure functions of ctx. Math.random is replaced by a
// deterministic PRNG seeded from the node ID so output is stable.
func executeScript(d *Document, src string, defs []scriptInput, n *Node, w, h float64) ([]*Node, error) {
	vm := goja.New()
	timer := time.AfterFunc(scriptTimeLimit, func() { vm.Interrupt("script time limit exceeded") })
	defer timer.Stop()

	// Deterministic Math.random (xorshift32 seeded by node ID).
	seed := uint32(2166136261)
	for _, c := range n.ID {
		seed = seed*16777619 ^ uint32(c)
	}
	if seed == 0 {
		seed = 1
	}
	s := seed
	vm.Set("Math", map[string]any{
		"random": func() float64 {
			s ^= s << 13
			s ^= s >> 17
			s ^= s << 5
			return float64(s) / 4294967296.0
		},
		"floor": math.Floor, "ceil": math.Ceil, "round": math.Round,
		"abs": math.Abs, "min": math.Min, "max": math.Max,
		"pow": math.Pow, "sqrt": math.Sqrt, "PI": math.Pi,
	})

	if _, err := vm.RunString(src); err != nil {
		return nil, fmt.Errorf("script parse: %w", err)
	}
	gen, ok := goja.AssertFunction(vm.Get("generate"))
	if !ok {
		return nil, fmt.Errorf("script: no generate(ctx) function")
	}

	// Merge header defaults with the node's inputs map.
	inputs := map[string]any{}
	for _, in := range defs {
		inputs[in.Name] = in.Def
	}
	if m, ok := n.get("inputs"); ok {
		if mm, ok := m.(map[string]any); ok {
			for k, v := range mm {
				inputs[k] = v
			}
		}
	}
	// Resolved variables are read-only script inputs.
	vars := map[string]any{}
	t := d.nodeTheme(n)
	for name := range d.Variables {
		if v, ok := d.variableValue(name, t); ok {
			vars[name] = v
		}
	}
	ctx := map[string]any{
		"inputs": inputs, "width": w, "height": h, "variables": vars,
	}
	res, err := gen(goja.Undefined(), vm.ToValue(ctx))
	if err != nil {
		return nil, fmt.Errorf("script: %w", err)
	}
	out := res.Export()
	m, ok := out.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("script: generate must return {children: [...]}")
	}
	ch, _ := m["children"].([]any)
	var kids []*Node
	for i, item := range ch {
		b, err := json.Marshal(item)
		if err != nil {
			return nil, fmt.Errorf("script: child %d: %w", i, err)
		}
		cj := &nodeJSON{}
		if err := cj.UnmarshalJSON(b); err != nil {
			return nil, fmt.Errorf("script: child %d: %w", i, err)
		}
		kn, err := nodeFromJSON(cj)
		if err != nil {
			return nil, err
		}
		if kn.ID == "" {
			kn.ID = fmt.Sprintf("%s-gen-%d", n.ID, i)
		}
		kids = append(kids, kn)
	}
	return kids, nil
}

// ---------- expansion + convert (SCRIPT-03) ----------

// scriptKids returns generated children for a script node, for the
// expanded tree; they are derived output, never serialized.
func (d *Document) scriptKids(n *Node) ([]*Node, error) {
	r := d.scriptRunFor(n)
	return r.kids, r.err
}

// convertScript replaces a script node with a group holding a snapshot
// of its generated output — one undoable transaction (SCRIPT-03).
func (s *session) convertScript(e *expanded) error {
	n := e.node
	r := s.doc.scriptRunFor(n)
	if r.err != nil {
		return fmt.Errorf("convert: %w", r.err)
	}
	if len(r.kids) == 0 {
		return fmt.Errorf("convert: script produced no children")
	}
	parent, idx := n.Parent(), n.Index()
	return s.ws.Edit("Convert to layers", func(d *Document) error {
		g := &Node{Type: "group", ID: d.newID("group"), Props: map[string]any{
			"name": n.Str("name") + " (converted)",
		}}
		for _, k := range []string{"x", "y", "width", "height", "rotation", "opacity", "flipX", "flipY", "clip", "cornerRadius"} {
			if v, ok := n.get(k); ok {
				g.Set(k, cloneJSON(v))
			}
		}
		used := map[string]bool{}
		d.EachNode(func(x *Node) bool { used[x.ID] = true; return true })
		for _, k := range r.kids {
			ck := k.Clone()
			renumberIDs(d, ck, used)
			g.Children = append(g.Children, ck)
			ck.parent = g
		}
		if parent != nil {
			parent.Children[idx] = g
			g.parent = parent
		} else {
			d.Children[idx] = g
		}
		return nil
	})
}

// renumberIDs gives a subtree fresh IDs so converted output never
// collides with generated IDs elsewhere in the document; the used set
// accumulates IDs assigned in the same transaction.
func renumberIDs(d *Document, n *Node, used map[string]bool) {
	prefix := n.Type
	for i := 1; ; i++ {
		id := fmt.Sprintf("%s-%d", prefix, i)
		if !used[id] {
			n.ID = id
			used[id] = true
			break
		}
	}
	for _, c := range n.Children {
		renumberIDs(d, c, used)
	}
}
