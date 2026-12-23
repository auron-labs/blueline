package ble

// component_update.go compares a vendored component library with a newer
// revision of it: what changed in its components and contract, which
// instances in a design would break, and what becomes of the token bindings
// when they are replayed onto the new revision.

import (
	"blueline/internal/docpath"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
)

// ComponentChange names a reusable component by id.
type ComponentChange struct{ ID, Name string }

// TokenRetype is a contract token whose type changed.
type TokenRetype struct{ Name, From, To string }

// TokenDefault is a contract token whose default value changed.
type TokenDefault struct {
	Name, Type string
	From, To   any
}

// LibraryDiff is what changes in the library document itself.
type LibraryDiff struct {
	ComponentsAdded, ComponentsRemoved, ComponentsChanged []ComponentChange
	TokensAdded, TokensRemoved                            []ContractToken
	TokensRetyped                                         []TokenRetype
	TokensDefaultChanged                                  []TokenDefault
}

// Empty reports that nothing changed in the components or the contract.
func (d LibraryDiff) Empty() bool {
	return len(d.ComponentsAdded)+len(d.ComponentsRemoved)+len(d.ComponentsChanged)+len(d.TokensAdded)+
		len(d.TokensRemoved)+len(d.TokensRetyped)+len(d.TokensDefaultChanged) == 0
}

func componentIndex(d *Document) map[string]*Node {
	out := map[string]*Node{}
	for _, n := range d.Components() {
		out[n.ID] = n
	}
	return out
}

func sameJSON(a, b any) bool {
	x, errA := json.Marshal(a)
	y, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(x, y)
}

// libraryDefault is the library's own value for a contract token: the
// recorded default while it is bound, else the variable's value.
func (d *Document) libraryDefault(name string) any {
	if b, ok := d.ComponentLibrary().Bindings[name]; ok {
		return b.Default
	}
	if v := d.Variables[name]; v != nil {
		return v.Value
	}
	return nil
}

// DiffComponentLibraries compares the vendored copy with the newer revision.
// A component is changed when its serialized subtree differs.
func DiffComponentLibraries(vendored, next *Document) LibraryDiff {
	var diff LibraryDiff
	oldComps, newComps := componentIndex(vendored), componentIndex(next)
	for _, id := range sortedKeys(newComps) {
		old, ok := oldComps[id]
		switch {
		case !ok:
			diff.ComponentsAdded = append(diff.ComponentsAdded, ComponentChange{id, newComps[id].Str("name")})
		case !sameJSON(old, newComps[id]):
			diff.ComponentsChanged = append(diff.ComponentsChanged, ComponentChange{id, newComps[id].Str("name")})
		}
	}
	for _, id := range sortedKeys(oldComps) {
		if _, ok := newComps[id]; !ok {
			diff.ComponentsRemoved = append(diff.ComponentsRemoved, ComponentChange{id, oldComps[id].Str("name")})
		}
	}
	oldLib, newLib := vendored.ComponentLibrary(), next.ComponentLibrary()
	for _, token := range newLib.Contract {
		i := oldLib.ContractIndex(token.Name)
		switch {
		case i < 0:
			diff.TokensAdded = append(diff.TokensAdded, token)
		case oldLib.Contract[i].Type != token.Type:
			diff.TokensRetyped = append(diff.TokensRetyped, TokenRetype{token.Name, oldLib.Contract[i].Type, token.Type})
		default:
			from, to := vendored.libraryDefault(token.Name), next.libraryDefault(token.Name)
			if !sameJSON(from, to) {
				diff.TokensDefaultChanged = append(diff.TokensDefaultChanged, TokenDefault{token.Name, token.Type, from, to})
			}
		}
	}
	for _, token := range oldLib.Contract {
		if newLib.ContractIndex(token.Name) < 0 {
			diff.TokensRemoved = append(diff.TokensRemoved, token)
		}
	}
	return diff
}

// BreakingUsage is an instance that stops working when the library is
// replaced: its component is gone, or an override addresses a descendant that
// no longer exists. Path is the override key for the second kind.
type BreakingUsage struct {
	Instance, Component, Path string
}

// Removed reports that the instance's component no longer exists.
func (u BreakingUsage) Removed() bool { return u.Path == "" }

// BreakingUsages lists the instances in d of the library imported as alias
// that would break if next replaced it. Overrides that were already invalid
// are not reported.
func (d *Document) BreakingUsages(alias string, next *Document) []BreakingUsage {
	after := d.Clone()
	after.libs = maps.Clone(d.libs)
	if after.libs == nil {
		after.libs = map[string]*Document{}
	}
	after.libs[alias] = next
	var out []BreakingUsage
	d.EachNode(func(n *Node) bool {
		if !strings.HasPrefix(n.RefID(), alias+":") {
			return true
		}
		twin := after.FindLocal(n.ID)
		if twin == nil || after.Reusable(n.RefID()) == nil {
			out = append(out, BreakingUsage{Instance: n.ID, Component: n.RefID()})
			return true
		}
		for _, path := range sortedKeys(n.descendantsMap()) {
			if d.checkDescendantPath(n, path) == nil && after.checkDescendantPath(twin, path) != nil {
				out = append(out, BreakingUsage{Instance: n.ID, Component: n.RefID(), Path: path})
			}
		}
		return true
	})
	return out
}

// BindingLoss is a binding that cannot be carried onto a newer revision.
type BindingLoss struct{ Token, Reason string }

type bindingReplay struct {
	systemPath string
	system     *Document
	targets    map[string]BindingTarget
	losses     []BindingLoss
}

// planBindingReplay decides, for each binding of vendored, whether it still
// type-checks against the contract of d, the newer revision.
func (d *Document) planBindingReplay(vendored *Document) (*bindingReplay, error) {
	prev := vendored.ComponentLibrary()
	plan := &bindingReplay{targets: map[string]BindingTarget{}}
	if prev == nil || len(prev.Bindings) == 0 {
		return plan, nil
	}
	alias := prev.bindingAlias()
	targets := map[string]BindingTarget{}
	usesSystem := false
	for name, b := range prev.Bindings {
		if token, ok := b.BoundToken(alias); ok {
			targets[name], usesSystem = BindingTarget{Token: token}, true
		} else {
			targets[name] = BindingTarget{Literal: b.Value}
		}
	}
	if usesSystem {
		if vendored.Imports[alias] == "" {
			return nil, fmt.Errorf("the library no longer imports its design system %q", alias)
		}
		plan.systemPath = docpath.Canonical(vendored.ImportPath(alias))
		var err error
		if plan.system, err = OpenBindingSystem(plan.systemPath); err != nil {
			return nil, fmt.Errorf("design system for the bindings: %w", err)
		}
	}
	lib := d.ComponentLibrary()
	for _, name := range sortedKeys(targets) {
		i := lib.ContractIndex(name)
		switch {
		case i < 0:
			plan.losses = append(plan.losses, BindingLoss{name, "removed from the contract"})
		case d.Variables[name] == nil:
			plan.losses = append(plan.losses, BindingLoss{name, "the new revision has no variable for it"})
		default:
			if err := checkBindingTarget(lib.Contract[i], targets[name], plan.system); err != nil {
				plan.losses = append(plan.losses, BindingLoss{name, strings.TrimPrefix(err.Error(), "$"+name+": ")})
				continue
			}
			plan.targets[name] = targets[name]
		}
	}
	return plan, nil
}

// BindingLosses lists the bindings of vendored that a replay onto next would
// drop, without changing anything: tokens removed from the contract, and
// tokens whose new type no longer fits what they are bound to.
func BindingLosses(vendored, next *Document) ([]BindingLoss, error) {
	plan, err := next.planBindingReplay(vendored)
	if err != nil {
		return nil, err
	}
	return plan.losses, nil
}

// ReplayBindings binds d, a fresh copy of a newer revision, the way vendored
// was bound. Defaults are read from d, never carried over. Bindings that no
// longer fit are left out and returned. d must be placed where it will live
// (see SetDir) because the binding import is relative to it.
func (d *Document) ReplayBindings(vendored *Document) ([]BindingLoss, error) {
	if d.dir == "" {
		return nil, errors.New("place the library before replaying bindings")
	}
	plan, err := d.planBindingReplay(vendored)
	if err != nil {
		return nil, err
	}
	if len(plan.targets) > 0 {
		if err := d.bindContract(plan.systemPath, plan.system, plan.targets); err != nil {
			return nil, err
		}
	}
	return plan.losses, nil
}

// ReplaceDocument swaps in a document read afresh from disk and forgets the
// undo history, which described the document that was replaced.
func (w *Workspace) ReplaceDocument(next *Document) {
	w.Doc.ReplaceWith(next)
	w.ClearHistory()
	w.text, w.textDoc = nil, nil
	w.committed() // keeps CommittedText current
	w.Dirty = false
	if w.OnRestore != nil {
		w.OnRestore()
	}
}
