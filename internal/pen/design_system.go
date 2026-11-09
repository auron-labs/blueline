package pen

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
)

// PenpocMetadata is PenPOC's optional extension to the .pen format.
type PenpocMetadata struct {
	SchemaVersion     int                   `json:"schemaVersion"`
	DesignSystem      *DesignSystemMetadata `json:"designSystem,omitempty"`
	DesignSystemAlias string                `json:"designSystemAlias,omitempty"`
	// Fonts are font files imported into this document, as paths relative to
	// the document's folder.
	Fonts []string `json:"fonts,omitempty"`
	// Comments are review notes pinned to layers.
	Comments []Comment `json:"comments,omitempty"`
}

type DesignSystemMetadata struct {
	Title      string                       `json:"title"`
	Overview   string                       `json:"overview,omitempty"`
	Tokens     map[string]TokenMetadata     `json:"tokens,omitempty"`
	TextStyles map[string]TextStyleMetadata `json:"textStyles,omitempty"`
	Components map[string]ComponentMetadata `json:"components,omitempty"`
}

type TokenMetadata struct {
	Group       string `json:"group,omitempty"`
	Description string `json:"description,omitempty"`
	DTCGType    string `json:"dtcgType,omitempty"`
	Unit        string `json:"unit,omitempty"`
	RenamedTo   string `json:"renamedTo,omitempty"`
}

type TextStyleMetadata struct {
	Group       string            `json:"group,omitempty"`
	Description string            `json:"description,omitempty"`
	Properties  map[string]string `json:"properties"`
}

type ComponentMetadata struct {
	Group       string `json:"group,omitempty"`
	Description string `json:"description,omitempty"`
}

func (p *PenpocMetadata) Clone() *PenpocMetadata {
	if p == nil {
		return nil
	}
	c := *p
	c.Fonts = slices.Clone(p.Fonts)
	c.Comments = cloneComments(p.Comments)
	if p.DesignSystem != nil {
		s := *p.DesignSystem
		if s.Tokens != nil {
			s.Tokens = map[string]TokenMetadata{}
			for name, token := range p.DesignSystem.Tokens {
				s.Tokens[name] = token
			}
		}
		if s.TextStyles != nil {
			s.TextStyles = map[string]TextStyleMetadata{}
			for name, style := range p.DesignSystem.TextStyles {
				style.Properties = cloneStringMap(style.Properties)
				s.TextStyles[name] = style
			}
		}
		if s.Components != nil {
			s.Components = map[string]ComponentMetadata{}
			for id, component := range p.DesignSystem.Components {
				s.Components[id] = component
			}
		}
		c.DesignSystem = &s
	}
	return &c
}

func (d *Document) DesignSystem() *DesignSystemMetadata {
	if d.Penpoc == nil {
		return nil
	}
	return d.Penpoc.DesignSystem
}

func NewDesignSystem(title string) *Document {
	d := NewDocument()
	d.Penpoc = &PenpocMetadata{SchemaVersion: 1, DesignSystem: &DesignSystemMetadata{Title: title}}
	return d
}

func ReadDesignSystem(path string) (*Document, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	d, err := Parse(f, filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	if d.DesignSystem() == nil {
		return nil, fmt.Errorf("%s is not a design system; choose a metadata-marked system document", filepath.Base(path))
	}
	if err := d.libraryLoadError(); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *Document) libraryLoadError() error {
	for _, alias := range sortedKeys(d.libErrs) {
		return fmt.Errorf("library %s: %w", alias, d.libErrs[alias])
	}
	for _, alias := range sortedKeys(d.libs) {
		if err := d.libs[alias].libraryLoadError(); err != nil {
			return fmt.Errorf("library %s: %w", alias, err)
		}
	}
	return nil
}

// AttachDesignSystem commits the relative import and primary alias together.
func (w *Workspace) AttachDesignSystem(path string) error {
	if w.Doc.dir == "" {
		return fmt.Errorf("save the design before attaching a design system")
	}
	path = canonicalDocumentPath(path)
	if _, err := ReadDesignSystem(path); err != nil {
		return err
	}
	rel, err := filepath.Rel(w.Doc.dir, path)
	if err != nil {
		return err
	}
	return w.Edit("Choose design system", func(current *Document) error {
		d := current.Clone()
		if d.Imports == nil {
			d.Imports = map[string]string{}
		}
		alias := ""
		for _, name := range sortedKeys(d.Imports) {
			if canonicalDocumentPath(d.ImportPath(name)) == path {
				alias = name
				break
			}
		}
		if alias == "" {
			base := strings.TrimSuffix(strings.TrimSuffix(filepath.Base(path), ".pen"), ".lib")
			base = strings.Map(func(r rune) rune {
				if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
					return r
				}
				return '-'
			}, base)
			if base == "" {
				base = "system"
			}
			alias = base
			for i := 2; d.Imports[alias] != ""; i++ {
				alias = fmt.Sprintf("%s-%d", base, i)
			}
		}
		d.Imports[alias] = filepath.ToSlash(rel)
		if d.Penpoc == nil {
			d.Penpoc = &PenpocMetadata{SchemaVersion: 1}
		}
		d.Penpoc.DesignSystemAlias = alias
		if err := d.loadLibraries(map[string]bool{}); err != nil {
			return err
		}
		if err := d.libraryLoadError(); err != nil {
			return err
		}
		if lib := d.Library(alias); lib == nil || lib.DesignSystem() == nil {
			return fmt.Errorf("design system %s is unavailable", alias)
		}
		if err := d.Validate(); err != nil {
			return err
		}
		*current = *d
		current.attach()
		return nil
	})
}

// ReloadLibraries replaces derived dependencies only after the new set validates.
func (d *Document) ReloadLibraries() error {
	candidate := d.Clone()
	if err := candidate.loadLibraries(map[string]bool{}); err != nil {
		return err
	}
	if err := candidate.libraryLoadError(); err != nil {
		return err
	}
	if err := candidate.Validate(); err != nil {
		return err
	}
	d.libs, d.libErrs = candidate.libs, candidate.libErrs
	return nil
}

func (d *Document) DependsOnSystem(path string) bool {
	path = canonicalDocumentPath(path)
	for alias := range d.Imports {
		if canonicalDocumentPath(d.ImportPath(alias)) == path {
			return true
		}
		if library := d.Library(alias); library != nil && library.DependsOnSystem(path) {
			return true
		}
	}
	return false
}

// CatalogueTextField enumerates the token-backed properties of a text style.
type CatalogueTextField struct {
	Property, Suffix, Label, Kind string
	Value                         any
}

var CatalogueTextFields = []CatalogueTextField{
	{"fontFamily", "family", "Font family", "string", "Inter"},
	{"fontSize", "size", "Font size", "number", 16.},
	{"fontWeight", "weight", "Font weight", "number", 400.},
	{"letterSpacing", "tracking", "Letter spacing", "number", 0.},
	{"fill", "color", "Text color", "color", "#202430"},
	{"fontStyle", "style", "Font style", "string", "normal"},
}

func (d *Document) AddCatalogueTextStyle(name string) error {
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, "$:") {
		return fmt.Errorf("enter a text style name without $ or :")
	}
	system := d.DesignSystem()
	if system == nil {
		return fmt.Errorf("open a design system to add a text style")
	}
	if _, exists := system.TextStyles[name]; exists {
		return fmt.Errorf("text style %s already exists", name)
	}
	for _, field := range CatalogueTextFields {
		if d.Variables["type."+name+"."+field.Suffix] != nil {
			return fmt.Errorf("token type.%s.%s already exists; choose another style name", name, field.Suffix)
		}
	}
	if system.TextStyles == nil {
		system.TextStyles = map[string]TextStyleMetadata{}
	}
	if system.Tokens == nil {
		system.Tokens = map[string]TokenMetadata{}
	}
	style := TextStyleMetadata{Group: "Text", Properties: map[string]string{}}
	for _, field := range CatalogueTextFields {
		token := "type." + name + "." + field.Suffix
		if d.Variables == nil {
			d.Variables = map[string]*Variable{}
		}
		d.Variables[token] = &Variable{Type: field.Kind, Value: field.Value}
		style.Properties[field.Property] = "$" + token
		system.Tokens[token] = CatalogueTextTokenMetadata(field.Property)
	}
	system.TextStyles[name] = style
	return nil
}

func CatalogueTextTokenMetadata(property string) TokenMetadata {
	metadata := TokenMetadata{Group: "Typography"}
	switch property {
	case "fontFamily":
		metadata.DTCGType = "fontFamily"
	case "fontSize", "letterSpacing":
		metadata.DTCGType, metadata.Unit = "dimension", "px"
	case "fontWeight":
		metadata.DTCGType = "fontWeight"
	case "fill":
		metadata.DTCGType = "color"
	}
	return metadata
}

// PreviewDocument derives a specimen document that retains origin lookup while
// rendering only the temporary specimen node.
func PreviewDocument(source *Document, node *Node, theme Theme) *Document {
	d := *source
	d.ThemeOverride = Theme(cloneStringMap(theme))
	d.scripts = nil
	node = node.Clone()
	node.ID = "__catalogue_preview"
	for source.FindLocal(node.ID) != nil {
		node.ID += "_"
	}
	d.Children = append(slices.Clone(source.Children), node)
	return &d
}
