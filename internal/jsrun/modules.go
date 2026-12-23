package jsrun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/MoeForge/moejs"
	"github.com/jellydator/ttlcache/v3"
)

// Stamp is a file as a run read it; a zero stamp is a file that did not
// exist.
type Stamp struct {
	Path  string
	mtime int64
	size  int64
}

// StampOf is the file at path as it is now.
func StampOf(path string) Stamp {
	s := Stamp{Path: path}
	if fi, err := os.Stat(path); err == nil {
		s.mtime, s.size = fi.ModTime().UnixNano(), fi.Size()
	}
	return s
}

// Current reports whether the file is still as it was stamped.
func (s Stamp) Current() bool { return StampOf(s.Path) == s }

type moduleKey struct{ path, name string }

type compiledModule struct {
	stamp Stamp
	mod   *moejs.Module
}

// compiled keeps the modules of recent runs while their files are unchanged.
// Compiled modules are immutable; each run links its own graph.
var compiled = ttlcache.New(ttlcache.WithCapacity[moduleKey, compiledModule](256))

// Loader reads the module graph of one run: TypeScript and JSON files inside
// its root, which import each other by relative path, and the built-in
// modules imported by name.
type Loader struct {
	ctx      context.Context //nolint:containedctx // bounds compiling for one run; the loader lives as long
	root     string
	builtins map[string]func() (*moejs.Module, error)
	stamps   []Stamp
	paths    map[*moejs.Module]string
	loaded   map[string]*moejs.Module // by path: a file that two modules import is one module
	names    map[string]bool          // module names of the files read, as moejs reports them
}

// NewLoader loads modules from inside root, compiling under ctx. builtins
// are the modules a script imports by name.
func NewLoader(ctx context.Context, root string, builtins map[string]func() (*moejs.Module, error)) (*Loader, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("absolute path of %s: %w", root, err)
	}
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	return &Loader{ctx: ctx, root: root, builtins: builtins, paths: map[*moejs.Module]string{}, loaded: map[string]*moejs.Module{}, names: map[string]bool{}}, nil
}

// Link compiles the file at path and everything it imports into one module.
func (l *Loader) Link(path string) (*moejs.Module, error) {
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

// Stamps are the files the loader read, in the order it read them.
func (l *Loader) Stamps() []Stamp { return l.stamps }

// Read reports whether name is how the loader named a file it read.
func (l *Loader) Read(name string) bool { return l.names[name] }

// name is how moejs and error messages call a file: relative to the root
// when inside it.
func (l *Loader) name(path string) string {
	if rel, ok := l.within(path); ok {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(path)
}

func (l *Loader) within(path string) (string, bool) {
	rel, err := filepath.Rel(l.root, path)
	if err != nil || !filepath.IsLocal(rel) {
		return "", false
	}
	return rel, true
}

// module compiles the file at path (TypeScript, or JSON as its default
// export), reusing the compiled module when the file is unchanged.
func (l *Loader) module(path string) (*moejs.Module, error) {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	if mod := l.loaded[path]; mod != nil {
		return mod, nil
	}
	stamp := StampOf(path)
	l.stamps = append(l.stamps, stamp)
	name := l.name(path)
	l.names[name] = true
	key := moduleKey{path, name}
	if cached := compiled.Get(key); cached != nil && cached.Value().stamp == stamp {
		mod := cached.Value().mod
		l.paths[mod], l.loaded[path] = path, mod
		return mod, nil
	}
	src, err := os.ReadFile(path) //nolint:gosec // G304: the graph reads the files its scripts import, inside the root
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	var mod *moejs.Module
	if filepath.Ext(path) == ".json" {
		if !json.Valid(src) {
			return nil, fmt.Errorf("%s: not valid JSON", name)
		}
		mod, err = moejs.CompileWith(name, "export default "+string(src)+";", moejs.CompileOptions{Context: l.ctx})
	} else {
		mod, err = moejs.CompileWith(name, string(src), moejs.CompileOptions{TypeScript: true, Context: l.ctx})
	}
	if err != nil {
		return nil, fmt.Errorf("compile %s: %w", name, err)
	}
	compiled.Set(key, compiledModule{stamp, mod}, ttlcache.NoTTL)
	l.paths[mod], l.loaded[path] = path, mod
	return mod, nil
}

// resolve is the moejs resolver of the graph.
func (l *Loader) resolve(referrer moejs.Referrer, spec string) (*moejs.Module, error) {
	if builtin, ok := l.builtins[spec]; ok {
		return builtin()
	}
	if !strings.HasPrefix(spec, "./") && !strings.HasPrefix(spec, "../") {
		return nil, fmt.Errorf("only %s and relative .ts and .json files can be imported", l.builtinNames())
	}
	if ext := filepath.Ext(spec); ext != ".ts" && ext != ".json" {
		return nil, errors.New("only .ts and .json files can be imported")
	}
	from, ok := referrer.(*moejs.Module)
	if !ok || l.paths[from] == "" {
		return nil, errors.New("import from an unknown module")
	}
	path := filepath.Join(filepath.Dir(l.paths[from]), filepath.FromSlash(spec))
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	if _, ok := l.within(path); !ok {
		return nil, errors.New("imports must stay inside the project's .blueline folder, or the folder of a design outside a project")
	}
	return l.module(path)
}

func (l *Loader) builtinNames() string {
	names := slices.Sorted(maps.Keys(l.builtins))
	for i, name := range names {
		names[i] = strconv.Quote(name)
	}
	return strings.Join(names, ", ")
}

// compileLimit bounds compiling a file that is checked before it is written.
const compileLimit = 600 * time.Millisecond

// Validate checks a script file before it is written: a .ts file must
// compile, a .json file must parse. name is the file's path as the error
// names it.
func Validate(name, content string) error {
	if strings.HasSuffix(name, ".json") {
		var v any
		err := json.Unmarshal([]byte(content), &v)
		if syntax, ok := errors.AsType[*json.SyntaxError](err); ok {
			// Offset counts the bytes read, the offending one included.
			before := content[:max(0, syntax.Offset-1)]
			line, col := 1+strings.Count(before, "\n"), len(before)-strings.LastIndexByte(before, '\n')
			return fmt.Errorf("%s:%d:%d: invalid JSON: %w", name, line, col, err)
		}
		if err != nil {
			return fmt.Errorf("%s: invalid JSON: %w", name, err)
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), compileLimit)
	defer cancel()
	if _, err := moejs.CompileWith(name, content, moejs.CompileOptions{TypeScript: true, Context: ctx}); err != nil {
		return fmt.Errorf("compile %s: %w", name, err)
	}
	return nil
}
