package ble

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// ComponentLibraryMetadata marks a document as a reusable component library
// and records the design-system tokens it needs. Source and Bindings exist
// only in a copy vendored into a project.
type ComponentLibraryMetadata struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Revision    int             `json:"revision"`
	ContentHash string          `json:"contentHash,omitempty"`
	Contract    []ContractToken `json:"contract"`
	Source      *LibrarySource  `json:"source,omitempty"`
	// Bindings maps a contract token name to its binding. See component_binding.go.
	Bindings map[string]TokenBinding `json:"bindings,omitempty"`
	// BindingImport is the design-system import that bindings added.
	BindingImport *BindingImport `json:"bindingImport,omitempty"`
}

// ContractToken is a token the library needs; the library variable of the
// same name holds its default value.
type ContractToken struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Description string `json:"description,omitempty"`
}

// LibrarySource records which global library revision a vendored copy came from.
type LibrarySource struct {
	ID          string    `json:"id"`
	Revision    int       `json:"revision"`
	ContentHash string    `json:"contentHash"`
	VendoredAt  time.Time `json:"vendoredAt"`
}

func (m *ComponentLibraryMetadata) clone() *ComponentLibraryMetadata {
	c := *m
	c.Contract = slices.Clone(m.Contract)
	c.Bindings = make(map[string]TokenBinding, len(m.Bindings))
	for name, b := range m.Bindings {
		c.Bindings[name] = TokenBinding{Value: CloneValue(b.Value), Default: CloneValue(b.Default)}
	}
	if len(c.Bindings) == 0 {
		c.Bindings = nil
	}
	if m.BindingImport != nil {
		i := *m.BindingImport
		c.BindingImport = &i
	}
	if m.Source != nil {
		s := *m.Source
		c.Source = &s
	}
	return &c
}

// ComponentLibrary is the document's component-library metadata, or nil.
func (d *Document) ComponentLibrary() *ComponentLibraryMetadata {
	if d.Blueline == nil {
		return nil
	}
	return d.Blueline.ComponentLibrary
}

// NewComponentLibrary is an empty design-system document, so the catalogue
// can edit it, that also carries component-library metadata. The starter
// contract's tokens exist as variables with default values.
func NewComponentLibrary(id, name string) *Document {
	d := NewDesignSystem(name)
	d.Blueline.ComponentLibrary = &ComponentLibraryMetadata{ID: id, Name: name, Contract: []ContractToken{}}
	starter := []struct {
		name, vtype, description string
		value                    any
	}{
		{"primary", "color", "Brand and action colour", "#2563EB"},
		{"radius", "number", "Corner radius", json.Number("8")},
		{"font-sans", "string", "Interface font family", "Inter"},
	}
	for _, token := range starter {
		_ = d.AddContractToken(token.name, token.vtype, token.description, token.value)
	}
	return d
}

func contractDefault(vtype string) (any, error) {
	switch vtype {
	case "color":
		return "#000000", nil
	case "number":
		return json.Number("0"), nil
	case "string":
		return "", nil
	case "boolean":
		return false, nil
	}
	return nil, fmt.Errorf("unknown token type %q", vtype)
}

// AddContractToken adds the token to the contract and creates its variable
// when missing, using value (or the type's zero value when nil) as the
// default. An existing variable of another type is an error.
func (d *Document) AddContractToken(name, vtype, description string, value any) error {
	lib := d.ComponentLibrary()
	if lib == nil {
		return errors.New("open a component library to edit its contract")
	}
	name = strings.TrimSpace(name)
	if !validTokenName(name) || strings.Contains(name, " ") {
		return fmt.Errorf("invalid token name %q", name)
	}
	if lib.ContractIndex(name) >= 0 {
		return fmt.Errorf("contract token %s already exists", name)
	}
	zero, err := contractDefault(vtype)
	if err != nil {
		return err
	}
	if v := d.Variables[name]; v != nil {
		if v.Type != vtype {
			return fmt.Errorf("variable $%s is a %s, not a %s", name, v.Type, vtype)
		}
	} else {
		if value == nil {
			value = zero
		}
		if d.Variables == nil {
			d.Variables = map[string]*Variable{}
		}
		d.Variables[name] = &Variable{Type: vtype, Value: value}
	}
	lib.Contract = append(lib.Contract, ContractToken{Name: name, Type: vtype, Description: description})
	return nil
}

// RemoveContractToken drops the token from the contract. Its variable stays
// (as a private one) unless deleteVariable is set.
func (d *Document) RemoveContractToken(name string, deleteVariable bool) error {
	lib := d.ComponentLibrary()
	if lib == nil {
		return errors.New("open a component library to edit its contract")
	}
	i := lib.ContractIndex(name)
	if i < 0 {
		return fmt.Errorf("no contract token %s", name)
	}
	lib.Contract = slices.Delete(lib.Contract, i, i+1)
	if deleteVariable {
		d.DeleteVariable(name)
	}
	return nil
}

// RetypeContractToken changes the token's type and resets its variable to
// that type's zero value, since the old default no longer fits.
func (d *Document) RetypeContractToken(name, vtype string) error {
	lib := d.ComponentLibrary()
	if lib == nil {
		return errors.New("open a component library to edit its contract")
	}
	i := lib.ContractIndex(name)
	if i < 0 {
		return fmt.Errorf("no contract token %s", name)
	}
	if lib.Contract[i].Type == vtype {
		return nil
	}
	zero, err := contractDefault(vtype)
	if err != nil {
		return err
	}
	lib.Contract[i].Type = vtype
	d.Variables[name] = &Variable{Type: vtype, Value: zero}
	return nil
}

// ContractIndex is the position of the named token in the contract, or -1.
func (m *ComponentLibraryMetadata) ContractIndex(name string) int {
	return slices.IndexFunc(m.Contract, func(t ContractToken) bool { return t.Name == name })
}

// ComponentLibraryHash is the SHA-256 of the canonical document: its bytes
// without the revision, hash and source, and as if nothing were bound (every
// bound variable at its recorded default, the binding import absent). Those
// change without the library itself changing.
func (d *Document) ComponentLibraryHash() (string, error) {
	c := d.Clone()
	if lib := c.ComponentLibrary(); lib != nil {
		c.unbindAll()
		lib.Revision, lib.ContentHash, lib.Source = 0, "", nil
	}
	raw, err := c.Bytes()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// SealComponentLibrary records the library's name, then bumps the revision and
// stores the new hash only if the canonical document changed since the last
// seal. It reports whether it did. A vendored copy (one with a source) is never
// sealed: its revision and hash describe the global library it came from.
func (d *Document) SealComponentLibrary() (bool, error) {
	lib := d.ComponentLibrary()
	if lib == nil || lib.Source != nil {
		return false, nil
	}
	if system := d.DesignSystem(); system != nil && strings.TrimSpace(system.Title) != "" {
		lib.Name = system.Title
	}
	hash, err := d.ComponentLibraryHash()
	if err != nil || hash == lib.ContentHash {
		return false, err
	}
	lib.ContentHash = hash
	lib.Revision++
	return true, nil
}
