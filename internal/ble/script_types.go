package ble

// script_types.go: the TypeScript declarations that let editors and tsc check
// a project's scripts. Blueline itself only compiles and runs them.

import (
	_ "embed"
	"encoding/json"
	"maps"
	"slices"
	"strings"
)

//go:embed blueline.d.ts
var scriptTypesTemplate string

// ScriptTypes is blueline.d.ts, the declarations of the "blueline" module.
var ScriptTypes = strings.Replace(scriptTypesTemplate, scriptFunctionsMarker, scriptFunctionDeclarations(), 1)

// ScriptTSConfig is the tsconfig.json of a project's .blueline folder.
const ScriptTSConfig = `{
  "compilerOptions": {
    "strict": true,
    "noEmit": true,
    "module": "esnext",
    "moduleResolution": "bundler",
    "resolveJsonModule": true,
    "lib": ["es2023"],
    "types": []
  },
  "include": ["scripts/**/*.ts", "types/*.d.ts"]
}
`

// ProjectScriptTypes is project.d.ts: the token, text style and component names
// of the project's designs, which narrow what a script may look up. docs are
// the project's designs, design systems and libraries. A kind with no names
// stays a plain string.
func ProjectScriptTypes(docs []*Document) string {
	tokens, styles, components := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, d := range docs {
		for name := range d.Variables {
			tokens[name] = true
		}
		if system := d.DesignSystem(); system != nil {
			for name := range system.TextStyles {
				styles[name] = true
			}
		}
		for _, c := range d.Components() {
			components[c.ID] = true
		}
	}
	var b strings.Builder
	b.WriteString("// Names of this project's design systems, written by Blueline. Edits are overwritten.\n\ndeclare module \"blueline\" {\n  interface Registry {\n")
	for _, kind := range []struct {
		key   string
		names map[string]bool
	}{{"tokens", tokens}, {"textStyles", styles}, {"components", components}} {
		if len(kind.names) == 0 {
			continue
		}
		b.WriteString("    " + kind.key + ":")
		for _, name := range slices.Sorted(maps.Keys(kind.names)) {
			quoted, _ := json.Marshal(name)
			b.WriteString("\n      | " + string(quoted))
		}
		b.WriteString(";\n")
	}
	b.WriteString("  }\n}\n")
	return b.String()
}
