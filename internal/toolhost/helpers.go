package toolhost

// helpers.go implements define_helpers: JavaScript or TypeScript an agent
// defines once and every later execute call of the same client runs before its
// snippet, with that call's doc. Helpers live in memory, never in a design or the project.

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// helper is one named helper source.
type helper struct{ name, source string }

// defineHelpers adds, replaces or removes one helper. Helpers run in the order
// they were first defined, so one can use what an earlier one declares; a
// change after which they no longer run is refused.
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
	helpers := slices.Clone(c.helpers[c.clientID])
	i := slices.IndexFunc(helpers, func(h helper) bool { return h.name == name })
	removed := strings.TrimSpace(*p.Source) == ""
	switch {
	case !removed && i < 0:
		helpers = append(helpers, helper{name, *p.Source})
	case !removed:
		helpers[i].source = *p.Source
	case i >= 0:
		helpers = slices.Delete(helpers, i, i+1)
	}
	if err := checkHelpers(helpers); err != nil {
		return nil, fmt.Errorf("define_helpers: %w; helpers are unchanged", err)
	}
	if c.helpers == nil {
		c.helpers = map[string][]helper{}
	}
	c.helpers[c.clientID] = helpers
	names := make([]string, len(helpers))
	for i, h := range helpers {
		names[i] = h.name
	}
	out := map[string]any{"ok": true, "helpers": names}
	if removed {
		out["removed"] = name
	}
	return out, nil
}
