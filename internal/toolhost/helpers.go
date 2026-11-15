package toolhost

// helpers.go implements define_helpers: JavaScript an agent defines once and
// every later execute call of the same client runs before its snippet, with
// that call's doc. Helpers live in memory, never in a design or the project.

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/dop251/goja"
)

// helper is one named helper source.
type helper struct{ name, source string }

func (c *toolCall) defineHelpers() (any, error) {
	const required = "define_helpers: name and source required"
	p, err := decode[struct {
		Name   string  `json:"name"`
		Source *string `json:"source"`
	}](c, fixedError(required))
	name := strings.TrimSpace(p.Name)
	if err != nil || name == "" || p.Source == nil {
		return nil, errors.New(required)
	}
	if strings.TrimSpace(*p.Source) == "" {
		delete(c.helpers[c.clientID], name)
		return map[string]any{"ok": true, "removed": name, "helpers": c.helperNames()}, nil
	}
	if _, err := goja.Compile(name, *p.Source, false); err != nil {
		return nil, fmt.Errorf("define_helpers: %w", err)
	}
	if c.helpers == nil {
		c.helpers = map[string]map[string]string{}
	}
	if c.helpers[c.clientID] == nil {
		c.helpers[c.clientID] = map[string]string{}
	}
	c.helpers[c.clientID][name] = *p.Source
	return map[string]any{"ok": true, "helpers": c.helperNames()}, nil
}

func (c *toolCall) helperNames() []string {
	return slices.Sorted(maps.Keys(c.helpers[c.clientID]))
}

// clientHelpers is what the calling client defined, in name order.
func (c *toolCall) clientHelpers() []helper {
	defined := c.helpers[c.clientID]
	out := make([]helper, 0, len(defined))
	for _, name := range slices.Sorted(maps.Keys(defined)) {
		out = append(out, helper{name, defined[name]})
	}
	return out
}
