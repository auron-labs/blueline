package toolhost

// execute_responsive.go: the breakpoint helpers of `execute`'s `doc` binding.
// Overrides themselves are written by doc.set and doc.applyTextStyle with a
// {breakpoint} option.

import (
	"blueline/internal/ble"
	"errors"
	"fmt"
	"maps"
	"slices"
)

// breakpointOption is the breakpoint named by a doc method's options, "" when
// there is none. Other keys are refused, so that a misspelt one does not write
// the design itself; also lists those the method takes besides.
func breakpointOption(opts []map[string]any, also ...string) (string, error) {
	if len(opts) == 0 {
		return "", nil
	}
	var breakpoint string
	for _, key := range slices.Sorted(maps.Keys(opts[0])) {
		switch {
		case key == "breakpoint":
			id, ok := opts[0][key].(string)
			if !ok || id == "" {
				return "", errors.New("breakpoint must be a breakpoint id")
			}
			breakpoint = id
		case !slices.Contains(also, key):
			return "", fmt.Errorf("unknown option %q", key)
		}
	}
	return breakpoint, nil
}

// installResponsiveHelpers adds the methods that read and define the
// breakpoints of screens to doc.
func installResponsiveHelpers(doc map[string]any, d *ble.Document, note func(write bool, ids ...string)) {
	// breakpoints(screenId) → the screen's breakpoints, widest first, with
	// their overrides; breakpoints() → those of every screen that has some, by
	// screen id.
	doc["breakpoints"] = func(screen ...any) (any, error) {
		if len(screen) == 0 || screen[0] == nil {
			all := map[string][]ble.Breakpoint{}
			for _, n := range d.Children {
				if list := d.Breakpoints(n.ID); list != nil {
					all[n.ID] = list
				}
			}
			return plainJS(all)
		}
		id, ok := screen[0].(string)
		if n := d.FindLocal(id); !ok || n == nil || n.Parent() != nil || n.Type != "frame" {
			return nil, fmt.Errorf("doc.breakpoints: %v is not a screen, a top-level frame", screen[0])
		}
		note(false, id)
		return plainJS(append([]ble.Breakpoint{}, d.Breakpoints(id)...))
	}

	// setBreakpoint(screenId, {id, name, maxWidth, previewWidth,
	// previewHeight}) adds a breakpoint, or changes the fields given of the one
	// with that id.
	doc["setBreakpoint"] = func(screenID string, spec map[string]any) (bool, error) {
		id, _ := spec["id"].(string)
		if id == "" {
			return false, errors.New("doc.setBreakpoint: the breakpoint needs an id")
		}
		b := ble.Breakpoint{ID: id}
		if list := d.Breakpoints(screenID); list != nil {
			if i := slices.IndexFunc(list, func(o ble.Breakpoint) bool { return o.ID == id }); i >= 0 {
				b = list[i]
			}
		}
		sizes := map[string]*float64{"maxWidth": &b.MaxWidth, "previewWidth": &b.PreviewWidth, "previewHeight": &b.PreviewHeight}
		for _, key := range slices.Sorted(maps.Keys(spec)) {
			v := spec[key]
			switch {
			case key == "id":
			case key == "name":
				name, ok := v.(string)
				if !ok {
					return false, errors.New("doc.setBreakpoint: name must be a string")
				}
				b.Name = name
			case sizes[key] != nil:
				number, ok := ble.Number(v)
				if !ok {
					return false, fmt.Errorf("doc.setBreakpoint: %s must be a number", key)
				}
				*sizes[key] = number
			default:
				return false, fmt.Errorf("doc.setBreakpoint: unknown field %q; set overrides with doc.set(id, property, value, {breakpoint})", key)
			}
		}
		if err := d.SetBreakpoint(screenID, b); err != nil {
			return false, err
		}
		note(true, screenID)
		return true, nil
	}

	// removeBreakpoint(screenId, breakpointId) removes it with its overrides.
	doc["removeBreakpoint"] = func(screenID, id string) bool {
		removed := d.RemoveBreakpoint(screenID, id)
		if removed {
			note(true, screenID)
		}
		return removed
	}
}
