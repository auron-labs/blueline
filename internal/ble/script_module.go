package ble

// script_module.go: finds and compiles the modules of a script's graph. A
// script may import "blueline" and relative .ts and .json files inside the
// folder of its design; nothing else resolves.

import (
	"blueline/internal/docpath"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/MoeForge/moejs"
)

// compiledModules keeps compiled files between runs, by file and name, while
// the file's modification time and size are what they were. Compiled modules
// are immutable; each run links its own graph.
var compiledModules = struct {
	sync.Mutex
	m map[moduleKey]compiledModule
}{m: map[moduleKey]compiledModule{}}

type moduleKey struct{ path, name string }

type compiledModule struct {
	stamp fileStamp
	mod   *moejs.Module
}

const maxCompiledModules = 256

type scriptLoader struct {
	ctx    context.Context //nolint:containedctx // bounds compiling for one run; the loader lives as long
	root   string
	stamps []fileStamp
	paths  map[*moejs.Module]string
	loaded map[string]*moejs.Module // by path: a file that two modules import is one module
	names  map[string]bool          // module names of the files read, as moejs reports them
}

// newScriptLoader loads modules for a script in a design whose folder is
// dir. ctx bounds compiling.
func newScriptLoader(ctx context.Context, dir string) (*scriptLoader, error) {
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("absolute path of %s: %w", dir, err)
	}
	// Designs in any folder of a project share its scripts and data.
	if project, ok := docpath.EnclosingDesignDir(root); ok {
		root = project
	}
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	return &scriptLoader{ctx: ctx, root: root, paths: map[*moejs.Module]string{}, loaded: map[string]*moejs.Module{}, names: map[string]bool{}}, nil
}

func (l *scriptLoader) files() []string {
	files := make([]string, len(l.stamps))
	for i, s := range l.stamps {
		files[i] = s.path
	}
	return files
}

// name is how moejs and error messages call a file: relative to the root
// when inside it.
func (l *scriptLoader) name(path string) string {
	if rel, ok := l.within(path); ok {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(path)
}

func (l *scriptLoader) within(path string) (string, bool) {
	rel, err := filepath.Rel(l.root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

// module compiles the file at path (TypeScript, or JSON as its default
// export), reusing the compiled module when the file is unchanged.
func (l *scriptLoader) module(path string) (*moejs.Module, error) {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	if mod := l.loaded[path]; mod != nil {
		return mod, nil
	}
	stamp := stampOf(path)
	l.stamps = append(l.stamps, stamp)
	name := l.name(path)
	l.names[name] = true
	key := moduleKey{path, name}
	compiledModules.Lock()
	cached, ok := compiledModules.m[key]
	compiledModules.Unlock()
	if ok && cached.stamp == stamp {
		l.paths[cached.mod], l.loaded[path] = path, cached.mod
		return cached.mod, nil
	}
	src, err := os.ReadFile(path) //nolint:gosec // G304: the script graph reads files its design names, inside the design folder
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
	compiledModules.Lock()
	if len(compiledModules.m) >= maxCompiledModules {
		clear(compiledModules.m)
	}
	compiledModules.m[key] = compiledModule{stamp, mod}
	compiledModules.Unlock()
	l.paths[mod], l.loaded[path] = path, mod
	return mod, nil
}

var bluelineModule = sync.OnceValues(func() (*moejs.Module, error) {
	return moejs.Compile("blueline", bluelineModuleSource)
})

// resolve is the moejs resolver of a script's graph.
func (l *scriptLoader) resolve(referrer moejs.Referrer, spec string) (*moejs.Module, error) {
	if spec == "blueline" {
		return bluelineModule()
	}
	if !strings.HasPrefix(spec, "./") && !strings.HasPrefix(spec, "../") {
		return nil, errors.New(`only "blueline" and relative .ts and .json files can be imported`)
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

// ValidateScriptFile checks a script project file before it is written: a .ts
// file must compile, a .json file must parse. name is the file's path as the
// error names it.
func ValidateScriptFile(name, content string) error {
	if strings.HasSuffix(name, ".json") {
		var v any
		err := json.Unmarshal([]byte(content), &v)
		if syntax, ok := errors.AsType[*json.SyntaxError](err); ok {
			line, col := 1+strings.Count(content[:syntax.Offset], "\n"), int(syntax.Offset)-strings.LastIndex(content[:syntax.Offset], "\n")
			return fmt.Errorf("%s:%d:%d: invalid JSON: %w", name, line, col, err)
		}
		if err != nil {
			return fmt.Errorf("%s: invalid JSON: %w", name, err)
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*scriptTimeLimit)
	defer cancel()
	_, err := moejs.CompileWith(name, content, moejs.CompileOptions{TypeScript: true, Context: ctx})
	if err != nil {
		return fmt.Errorf("compile %s: %w", name, err)
	}
	return nil
}
