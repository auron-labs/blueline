package implementation

// tokens.go links a design system's tokens to the code's theme files. A
// stylesheet that declares the system's tokens is compared by value; any other
// theme file is hashed like all code.

import (
	"blueline/internal/ble"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
)

// TokensNode is the node id that links a design system's tokens. A layer id
// cannot contain "/", so no layer can take it.
const TokensNode = "$/tokens"

// tokensHash covers every token's value in every mode.
func tokensHash(d *ble.Document) (string, error) {
	data, err := json.Marshal(map[string]any{"themes": d.Themes, "variables": d.Variables})
	if err != nil {
		return "", fmt.Errorf("hash tokens: %w", err)
	}
	return hashBytes(data), nil
}

// linkHash is the design hash of the node a link names in d, and false when d
// has no such node. d may be nil.
func linkHash(d *ble.Document, id string) (hash string, found bool, err error) {
	if d == nil {
		return "", false, nil
	}
	if id == TokensNode {
		if d.DesignSystem() == nil {
			return "", false, nil
		}
		hash, err = tokensHash(d)
		return hash, err == nil, err
	}
	n := d.FindLocal(id)
	if n == nil {
		return "", false, nil
	}
	hash, err = DesignHash(n)
	return hash, err == nil, err
}

// LinkName checks that id can be linked in d, a screen, a component or the
// tokens of a design system, and returns its name.
func LinkName(d *ble.Document, id string) (string, error) {
	if id != TokensNode {
		n, err := Linkable(d, id)
		if err != nil {
			return "", err
		}
		return n.Name(), nil
	}
	if d.DesignSystem() == nil {
		return "", errors.New("only a design system has tokens to link")
	}
	return "Tokens", nil
}

// TokenDifference is a token whose value in the code is not the system's, in
// one mode ("" when the system has no modes).
type TokenDifference struct {
	Token  string `json:"token"`
	Mode   string `json:"mode,omitempty"`
	Design any    `json:"design"`
	Code   any    `json:"code"`
}

// TokenDrift is where the code's token values depart from the system's.
// Missing lists the system's tokens that no theme file declares; it is only
// known when every theme file of the link is compared by value.
type TokenDrift struct {
	Differs []TokenDifference `json:"differs,omitempty"`
	Missing []string          `json:"missing,omitempty"`
}

// cssTheme is a stylesheet's token declarations compared with a system.
type cssTheme struct {
	declared map[string]bool
	differs  []TokenDifference
}

// compareCSS compares the stylesheet at abs with the tokens of d by name and
// value. A token is compared in each mode the stylesheet declares it for:
// :root and @theme against the system's default mode, a dark or light
// selector against the mode of that name. ok is false for a file that is not
// a stylesheet declaring at least one of d's tokens, which is then hashed.
func compareCSS(d *ble.Document, abs string) (cmp cssTheme, ok bool) {
	if !strings.EqualFold(filepath.Ext(abs), ".css") {
		return cssTheme{}, false
	}
	data, err := os.ReadFile(filepath.Clean(abs))
	if err != nil {
		return cssTheme{}, false
	}
	byMode, err := ble.ParseCSSTokens(string(data))
	if err != nil {
		return cssTheme{}, false
	}
	axis := d.ModeAxis("")
	cmp.declared = map[string]bool{}
	for _, scope := range []string{"", "Light", "Dark"} {
		theme := ble.Theme{}
		var mode string
		if scope == "" {
			for a, modes := range d.Themes {
				if len(modes) > 0 {
					theme[a] = modes[0]
				}
			}
			mode = theme[axis]
		} else if i := slices.IndexFunc(d.Themes[axis], func(m string) bool { return strings.EqualFold(m, scope) }); i >= 0 {
			mode = d.Themes[axis][i]
			theme[axis] = mode
		} else {
			continue
		}
		for name, token := range byMode[scope] {
			if d.Variables[name] == nil {
				continue
			}
			cmp.declared[name] = true
			if want, _ := d.VariableValue(name, theme); !sameValue(want, token.Value) {
				cmp.differs = append(cmp.differs, TokenDifference{Token: name, Mode: mode, Design: want, Code: token.Value})
			}
		}
	}
	slices.SortFunc(cmp.differs, func(a, b TokenDifference) int {
		return strings.Compare(a.Token+"\x00"+a.Mode, b.Token+"\x00"+b.Mode)
	})
	return cmp, len(cmp.declared) > 0
}

// sameValue compares token values; CSS colour case does not matter.
func sameValue(a, b any) bool {
	if x, ok := a.(string); ok {
		y, ok := b.(string)
		// CSS may quote a font family the design stores bare.
		return ok && strings.EqualFold(strings.Trim(x, `"'`), strings.Trim(y, `"'`))
	}
	if x, ok := ble.Number(a); ok {
		y, ok := ble.Number(b)
		return ok && x == y
	}
	return reflect.DeepEqual(a, b)
}

// modeSelections are the modes a system's tokens have a value in, labelled by
// mode name, with the axis too when there are several axes.
func modeSelections(d *ble.Document) map[string]ble.Theme {
	selections := map[string]ble.Theme{}
	for axis, modes := range d.Themes {
		for _, mode := range modes {
			label := mode
			if len(d.Themes) > 1 {
				label = axis + "/" + mode
			}
			selections[label] = ble.Theme{axis: mode}
		}
	}
	if len(selections) == 0 {
		selections[""] = ble.Theme{}
	}
	return selections
}

// diffTokens lists the token values that differ between two versions of a
// design system, per token and mode, in name order.
func diffTokens(before, after *ble.Document) []DesignChange {
	names := map[string]bool{}
	for _, d := range []*ble.Document{before, after} {
		for name := range d.Variables {
			names[name] = true
		}
	}
	selections := map[string]ble.Theme{}
	for _, d := range []*ble.Document{before, after} {
		for label, theme := range modeSelections(d) {
			selections[label] = theme
		}
	}
	changes := make([]DesignChange, 0, len(names))
	for _, name := range slices.Sorted(maps.Keys(names)) {
		for _, mode := range slices.Sorted(maps.Keys(selections)) {
			was, hadBefore := before.VariableValue(name, selections[mode])
			is, hasAfter := after.VariableValue(name, selections[mode])
			change := DesignChange{Layer: name, Property: mode, Before: was, After: is}
			switch {
			case !hadBefore && !hasAfter, hadBefore && hasAfter && reflect.DeepEqual(was, is):
				continue
			case !hadBefore:
				change.Change = "added"
			case !hasAfter:
				change.Change = "removed"
			default:
				change.Change = "changed"
			}
			changes = append(changes, change)
		}
	}
	return changes
}
