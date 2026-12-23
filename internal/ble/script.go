package ble

// script.go: script nodes. A script node references a TypeScript module whose
// default export is defineScript({inputs, generate}); generate(ctx) runs in an
// isolated moejs runtime (no DOM, network or filesystem) and returns derived
// children rendered inside the node. "Convert to layers" snapshots the output
// as ordinary editable nodes.

import (
	"blueline/internal/docpath"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/MoeForge/moejs"
)

// ScriptInput declares one input a script's generate(ctx) receives.
type ScriptInput struct {
	Name string
	Type string // number|string|boolean|color
	Desc string
	Def  any
}

// ScriptRun is the cached output of running a script node: generated
// children, declared inputs, logs and errors.
type ScriptRun struct {
	Children []*Node
	Inputs   []ScriptInput
	// Logs are what the script wrote with console.log, warn and error.
	Logs []string
	Err  error
	// Files are the module graph: the script and every file it imports.
	Files []string

	key     string
	stamps  []fileStamp
	lookups []scriptLookup
}

// Uses reports whether path is in the script's module graph.
func (r *ScriptRun) Uses(path string) bool {
	want := docpath.Canonical(path)
	return slices.ContainsFunc(r.Files, func(f string) bool { return docpath.Canonical(f) == want })
}

// fileStamp is a module file as it was when a run read it; a zero stamp is a
// file that did not exist.
type fileStamp struct {
	path  string
	mtime int64
	size  int64
}

func stampOf(path string) fileStamp {
	s := fileStamp{path: path}
	if fi, err := os.Stat(path); err == nil {
		s.mtime, s.size = fi.ModTime().UnixNano(), fi.Size()
	}
	return s
}

const scriptTimeLimit = 300 * time.Millisecond

var errScriptTimeLimit = errors.New("script time limit exceeded")

// RunScript returns the cached run for a script node, running it again when
// the node's inputs, size or variables changed, when a file of its module
// graph changed, or when a design system lookup it made would now answer
// differently.
func (d *Document) RunScript(n *Node, meas Measurer) *ScriptRun {
	uri := n.Str("scriptUri")
	w, h := n.NumOr("width", 0), n.NumOr("height", 0)
	iv, _ := n.get("inputs")
	inputsRaw, _ := json.Marshal(iv)
	varsRaw := d.scriptVariables(n)
	key := fmt.Sprintf("%s|%g|%g|%s|%s", uri, w, h, inputsRaw, varsRaw)

	env := &scriptEnv{d: d, n: n, meas: meas}
	if d.scripts == nil {
		d.scripts = map[string]*ScriptRun{}
	}
	if r := d.scripts[n.ID]; r != nil && r.key == key && r.current(env) {
		return r
	}
	r := &ScriptRun{key: key}
	env.run = r
	r.Err = env.execute(uri, w, h, iv, varsRaw)
	if r.Err != nil {
		r.Children = nil
	}
	d.scripts[n.ID] = r
	return r
}

// current reports whether nothing the run read has changed since.
func (r *ScriptRun) current(env *scriptEnv) bool {
	for _, s := range r.stamps {
		if stampOf(s.path) != s {
			return false
		}
	}
	for _, l := range r.lookups {
		if lookupResult(l.call(env)) != l.result {
			return false
		}
	}
	return true
}

// scriptVariables is the design's variables resolved at the node, as JSON.
func (d *Document) scriptVariables(n *Node) []byte {
	vars := map[string]any{}
	t := d.NodeTheme(n)
	for name := range d.Variables {
		if v, ok := d.VariableValue(name, t); ok {
			vars[name] = v
		}
	}
	b, _ := json.Marshal(vars)
	return b
}

// scriptEnv is one run of a script node and what its native bindings use.
type scriptEnv struct {
	d    *Document
	n    *Node
	meas Measurer
	run  *ScriptRun
	rt   *moejs.Runtime
	// loader is the run's module graph, set once the script is loading.
	loader *scriptLoader
}

// execute loads the script's module graph and runs generate(ctx) in a new
// runtime, filling env.run. The runtime has no host bindings besides
// "blueline" and console, so a script is a pure function of its context.
// Math.random is replaced by a deterministic PRNG seeded from the node ID so
// output is stable.
func (env *scriptEnv) execute(uri string, w, h float64, inputs any, varsRaw []byte) error {
	ctx, cancel := context.WithTimeoutCause(context.Background(), scriptTimeLimit, errScriptTimeLimit)
	defer cancel()

	mod, err := env.load(ctx, uri)
	if err != nil {
		return err
	}
	rt := moejs.NewRuntime(moejs.Options{MutableIntrinsics: true, DisableDynamicCode: true, MemoryLimit: 64 << 20})
	env.rt = rt
	// The runtime is dropped after the run, so a late interrupt harms nothing.
	stop := context.AfterFunc(ctx, func() { rt.Interrupt(context.Cause(ctx)) })
	defer stop()
	err = func() error {
		if err := env.install(rt); err != nil {
			return err
		}
		if err := rt.Load(mod); err != nil {
			return fmt.Errorf("load script module: %w", err)
		}
		def, ok := rt.Export("default")
		if !ok || !def.IsObject() {
			return errors.New("the default export must be defineScript({inputs, generate})")
		}
		if err := env.readInputs(rt, def); err != nil {
			return err
		}
		gen, err := rt.Get(def, "generate")
		if err != nil {
			return fmt.Errorf("read generate: %w", err)
		}
		arg, err := rt.ParseJSON(env.contextJSON(w, h, inputs, varsRaw))
		if err != nil {
			return fmt.Errorf("parse script context: %w", err)
		}
		res, err := rt.CallFunction(gen, moejs.Undefined(), arg)
		if errors.Is(err, moejs.ErrNotCallable) {
			return errors.New("generate must be a function")
		}
		if err != nil {
			return fmt.Errorf("call generate: %w", err)
		}
		out, err := rt.AppendJSON(nil, res)
		if err != nil {
			return fmt.Errorf("generate returned a value that is not JSON: %w", err)
		}
		return env.readChildren(out)
	}()
	if err != nil {
		return env.describe(err)
	}
	return nil
}

// load compiles the script at uri and its imports into one linked module.
func (env *scriptEnv) load(ctx context.Context, uri string) (*moejs.Module, error) {
	path, err := env.d.ResolveURI(uri)
	if err != nil {
		return nil, err
	}
	if filepath.Ext(path) != ".ts" {
		return nil, fmt.Errorf("%s: script nodes run TypeScript modules (.ts)", uri)
	}
	l, err := newScriptLoader(ctx, env.d.dir)
	if err != nil {
		return nil, err
	}
	env.loader = l
	defer func() { env.run.stamps, env.run.Files = l.stamps, l.files() }()
	entry, err := l.module(path)
	if err != nil {
		return nil, err
	}
	mod, err := moejs.Link(entry, l.resolve)
	if err != nil {
		return nil, fmt.Errorf("link script modules: %w", err)
	}
	return mod, nil
}

// contextJSON is the ctx argument: the node's inputs over the declared
// defaults, its size and the resolved variables.
func (env *scriptEnv) contextJSON(w, h float64, given any, varsRaw []byte) []byte {
	merged := map[string]any{}
	for _, in := range env.run.Inputs {
		merged[in.Name] = in.Def
	}
	if m, ok := given.(map[string]any); ok {
		for k, v := range m {
			merged[k] = v
		}
	}
	b, _ := json.Marshal(map[string]any{"inputs": merged, "width": w, "height": h, "variables": json.RawMessage(varsRaw)})
	return b
}

// readInputs reads the input definitions of the default export.
func (env *scriptEnv) readInputs(rt *moejs.Runtime, def moejs.Value) error {
	v, err := rt.Get(def, "inputs")
	if err != nil {
		return fmt.Errorf("read inputs: %w", err)
	}
	if v.IsUndefined() || v.IsNull() {
		return nil
	}
	raw, err := rt.AppendJSON(nil, v)
	if err != nil {
		return fmt.Errorf("inputs: %w", err)
	}
	inputs, err := parseScriptInputs(raw)
	env.run.Inputs = inputs
	return err
}

// parseScriptInputs reads {name: {type, default?, description?}} in the order
// it is written.
func parseScriptInputs(raw []byte) ([]ScriptInput, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, errors.New("inputs must be an object of input definitions")
	}
	var out []ScriptInput
	for dec.More() {
		t, _ := dec.Token()
		name := t.(string)
		var def struct {
			Type        string `json:"type"`
			Default     any    `json:"default"`
			Description string `json:"description"`
		}
		if err := dec.Decode(&def); err != nil {
			return nil, fmt.Errorf("input %q: %w", name, err)
		}
		in := ScriptInput{Name: name, Type: def.Type, Desc: def.Description, Def: def.Default}
		switch in.Type {
		case "number":
			if in.Def == nil {
				in.Def = 0.0
			}
		case "boolean":
			if in.Def == nil {
				in.Def = false
			}
		case "string", "color":
			if in.Def == nil {
				in.Def = ""
			}
		default:
			return nil, fmt.Errorf("input %q: type must be number, string, boolean or color", name)
		}
		out = append(out, in)
	}
	return out, nil
}

// readChildren turns generate's result into nodes. A child without an id gets
// "<node>-gen-<index>".
func (env *scriptEnv) readChildren(out []byte) error {
	var res struct {
		Children *[]json.RawMessage `json:"children"`
	}
	if err := json.Unmarshal(out, &res); err != nil || res.Children == nil {
		return errors.New("generate must return {children: [...]}")
	}
	for i, item := range *res.Children {
		cj := &nodeJSON{}
		if err := cj.UnmarshalJSON(item); err != nil {
			return fmt.Errorf("child %d: %w", i, err)
		}
		kn, err := nodeFromJSON(cj)
		if err != nil {
			return fmt.Errorf("child %d: %w", i, err)
		}
		if kn.ID == "" {
			kn.ID = fmt.Sprintf("%s-gen-%d", env.n.ID, i)
		}
		env.run.Children = append(env.run.Children, kn)
	}
	return nil
}

var stackFrame = regexp.MustCompile(`\(?([^\s()]+):(\d+):(\d+)\)?$`)

// describe words a failure of the run, naming the script file and line where
// the engine gives a position.
func (env *scriptEnv) describe(err error) error {
	var exc *moejs.Exception
	switch {
	case errors.Is(err, errScriptTimeLimit), errors.Is(err, context.DeadlineExceeded):
		return errScriptTimeLimit
	case errors.Is(err, moejs.ErrMemoryLimit):
		return errors.New("script memory limit exceeded")
	case errors.As(err, &exc):
		msg, _, _ := strings.Cut(exc.Error(), "\n") // "Name: message" for an Error, else the thrown value
		trace := env.rt.StackTrace(exc)
		if trace == "" {
			trace = exc.Stack // a thrown value that is not an Error
		}
		for _, line := range strings.Split(trace, "\n") {
			m := stackFrame.FindStringSubmatch(strings.TrimSpace(line))
			if m != nil && env.loader.names[m[1]] {
				return fmt.Errorf("%s:%s:%s: %s", m[1], m[2], m[3], msg)
			}
		}
		return errors.New(msg)
	}
	return err
}

// scriptSeed is the PRNG seed of a node's Math.random.
func scriptSeed(id string) uint32 {
	seed := uint32(2166136261)
	for _, c := range id {
		seed = seed*16777619 ^ uint32(c) //nolint:gosec // G115: c is a rune from range, always non-negative
	}
	if seed == 0 {
		seed = 1
	}
	return seed
}

// ConvertScript replaces a script node with a group of its output.
func (w *Workspace) ConvertScript(n *Node, meas Measurer) error {
	r := w.Doc.RunScript(n, meas)
	if r.Err != nil {
		return fmt.Errorf("convert: %w", r.Err)
	}
	if len(r.Children) == 0 {
		return errors.New("convert: script produced no children")
	}
	return w.Edit("Convert to layers", func(d *Document) error {
		d.convertScript(n, r.Children)
		return nil
	})
}

// convertScript puts a group holding copies of kids, the output of script layer
// n, in its place, and returns the group.
func (d *Document) convertScript(n *Node, kids []*Node) *Node {
	parent, idx := n.Parent(), n.Index()
	newID := d.IDAllocator()
	g := &Node{Type: "group", ID: newID("group"), props: map[string]any{
		"name": n.Str("name") + " (converted)",
	}}
	// The rest of the layer's own properties draw and place the group as before.
	for k, v := range n.props {
		if k != "name" && k != "scriptUri" && k != "inputs" {
			g.Set(k, CloneValue(v))
		}
	}
	for _, k := range kids {
		ck := k.Clone()
		renumberIDs(ck, newID)
		g.AppendChild(ck)
	}
	n.Remove()
	d.Insert(parent, idx, g)
	return g
}

// renumberIDs gives a subtree fresh IDs so converted output never
// collides with generated IDs elsewhere in the document.
func renumberIDs(n *Node, newID func(prefix string) string) {
	n.ID = newID(n.Type)
	for _, c := range n.children {
		renumberIDs(c, newID)
	}
}

// scriptKids returns generated children for a script node, for the
// expanded tree; they are derived output, never serialized.
func (d *Document) scriptKids(n *Node, meas Measurer) ([]*Node, error) {
	r := d.RunScript(n, meas)
	return r.Children, r.Err
}
