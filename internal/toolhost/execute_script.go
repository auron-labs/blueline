package toolhost

// execute_script.go: runs an execute snippet and the client's helpers in a
// moejs runtime, as TypeScript with the types stripped.

import (
	"blueline/internal/jsrun"
	"context"
	"errors"
	"fmt"

	"github.com/MoeForge/moejs"
)

const snippetName = "snippet"

// functionBodyLine is the line a function body starts on in the text
// moejs.CompileFunctionTS compiles, which stack traces refer to.
const functionBodyLine = 3

// compileTS compiles src as a TypeScript script, whose last expression is its
// completion value.
func compileTS(ctx context.Context, name, src string) (*moejs.Script, error) {
	s, err := moejs.CompileScriptWith(name, src, moejs.CompileOptions{TypeScript: true, Context: ctx})
	return s, syntaxFailure(err)
}

// compileSnippet compiles a snippet as a script. Only a script that does not
// compile is retried as a function body, where a top-level `return` is legal;
// if that fails too, the script's syntax error is the one reported.
func compileSnippet(ctx context.Context, src string) (script *moejs.Script, isFunction bool, err error) {
	script, err = compileTS(ctx, snippetName, src)
	if err == nil {
		return script, false, nil
	}
	if fn, ferr := moejs.CompileFunctionTS(snippetName, "", src, moejs.FunctionOptions{Context: ctx}); ferr == nil {
		return fn, true, nil
	}
	return nil, false, err
}

// syntaxFailure words a syntax error as agents have read it: "SyntaxError:
// message" and the position.
func syntaxFailure(err error) error {
	if se, ok := errors.AsType[*moejs.SyntaxError](err); ok {
		return fmt.Errorf("SyntaxError: %s (line %d, column %d)", se.Message, se.Line, se.Column)
	}
	return err
}

// errHelperCheckDoc ends checkHelpers at a helper's first doc call while it
// loads: what doc returns depends on the design each execute call runs on.
var errHelperCheckDoc = errors.New("doc called while checking helpers")

// checkHelpers runs helpers as an execute call does before its snippet, but
// without a design, and reports the first that fails before calling doc.
func checkHelpers(helpers []helper) error {
	js, err := jsrun.New(snippetTimeLimit, fmt.Errorf("helpers stopped after %s", snippetTimeLimit), jsrun.Options{})
	if err != nil {
		return err
	}
	defer js.Close()

	call := js.Function("doc", 0, func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		return moejs.Undefined(), errHelperCheckDoc
	})
	stub, err := compileTS(js.Ctx, "doc", "(call) => new Proxy({}, {get: () => call})")
	var newDoc, doc moejs.Value
	if err == nil {
		newDoc, err = js.RunScript(stub)
	}
	if err == nil {
		doc, err = js.CallFunction(newDoc, moejs.Undefined(), call)
	}
	if err == nil {
		err = js.SetGlobal("doc", doc)
	}
	if err != nil {
		return fmt.Errorf("install doc: %w", err)
	}
	if name, err := runHelpers(js, helpers); err != nil && !errors.Is(err, errHelperCheckDoc) {
		return fmt.Errorf("helper %q: %w", name, snippetFailure(js, err, len(helpers), 0))
	}
	return nil
}

// runHelpers runs helpers in order, and on a failure returns the name of the
// helper that failed and its error.
func runHelpers(js *jsrun.Run, helpers []helper) (string, error) {
	for i, h := range helpers {
		script, err := compileTS(js.Ctx, helperScript(i), h.source)
		if err == nil {
			_, err = js.RunScript(script)
		}
		if err != nil {
			return h.name, err //nolint:wrapcheck // callers word the engine's error with snippetFailure
		}
	}
	return "", nil
}

// runScripts runs the helpers, then the snippet, in a new runtime with doc
// installed, and returns the snippet's result.
func runScripts(input string, doc map[string]any, helpers []helper) (any, error) {
	js, err := jsrun.New(snippetTimeLimit, fmt.Errorf("snippet stopped after %s; no changes applied", snippetTimeLimit), jsrun.Options{})
	if err != nil {
		return nil, err
	}
	defer js.Close()

	snippet, isFunction, err := compileSnippet(js.Ctx, input)
	if err != nil {
		return nil, err
	}
	natives := make(map[string]any, len(doc))
	for name, fn := range doc {
		natives[name] = bindFunc(js.Runtime, name, fn)
	}
	if err := js.SetGlobal("doc", natives); err != nil {
		return nil, fmt.Errorf("install doc: %w", err)
	}
	if name, err := runHelpers(js, helpers); err != nil {
		return nil, fmt.Errorf("helper %q: %w", name, snippetFailure(js, err, len(helpers), 0))
	}
	res, err := js.RunScript(snippet)
	if err == nil && isFunction {
		res, err = js.CallFunction(res, moejs.Undefined())
	}
	if err != nil {
		offset := 0
		if isFunction {
			offset = functionBodyLine - 1
		}
		return nil, snippetFailure(js, err, len(helpers), offset)
	}
	out, err := js.ToGo(res)
	if err != nil {
		return nil, fmt.Errorf("result: %w", err)
	}
	return out, nil
}

func helperScript(i int) string { return fmt.Sprintf("helper-%d", i) }

// snippetFailure words an exception a snippet threw as its message and the
// line of the snippet or helper that threw it; lineOffset is the lines of
// wrapper text before the snippet. The stack's innermost frame is often a doc
// function, which has no line to fix.
func snippetFailure(js *jsrun.Run, err error, helpers, lineOffset int) error {
	if stopped := js.Stopped(err); stopped != nil {
		return stopped
	}
	exc, ok := errors.AsType[*moejs.Exception](err)
	if !ok {
		return fmt.Errorf("script error: %w", err)
	}
	msg := jsrun.Message(exc)
	if at, ok := js.Where(exc, func(name string) bool { return isScriptName(name, helpers) }); ok {
		return fmt.Errorf("%s (line %d, column %d)", msg, at.Line-lineOffset, at.Column)
	}
	return errors.New(msg)
}

func isScriptName(name string, helpers int) bool {
	if name == snippetName {
		return true
	}
	for i := range helpers {
		if name == helperScript(i) {
			return true
		}
	}
	return false
}
