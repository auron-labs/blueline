package ble

import (
	"blueline/internal/docpath"
	"blueline/internal/textfmt"
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
)

// BluelineMetadata is the "blueline" object of a .ble document: design
// system, libraries, fonts, comments and free-form metadata.
type BluelineMetadata struct {
	SchemaVersion     int                   `json:"schemaVersion"`
	DesignSystem      *DesignSystemMetadata `json:"designSystem,omitempty"`
	DesignSystemAlias string                `json:"designSystemAlias,omitempty"`
	// ComponentLibrary marks the document as a reusable component library.
	ComponentLibrary *ComponentLibraryMetadata `json:"componentLibrary,omitempty"`
	// Art marks the document as an art file, whose top-level frames are
	// artboards.
	Art *ArtMetadata `json:"art,omitempty"`
	// Fonts are font files imported into this document, as paths relative to
	// the document's folder.
	Fonts    []string  `json:"fonts,omitempty"`
	Comments []Comment `json:"comments,omitempty"`
	// Metadata is free-form text the person or an agent attaches to the
	// design, such as the route or URL it mocks up.
	Metadata map[string]string `json:"metadata,omitempty"`
	// LayerMetadata is the same kind of text on layers, by layer id.
	LayerMetadata map[string]map[string]MetadataEntry `json:"layerMetadata,omitempty"`
	// KeptValues are literals that equal a token and are to stay literals, by
	// layer id and then property.
	KeptValues map[string]map[string]any `json:"keptValues,omitempty"`
	// Responsive holds the breakpoints of screens, by the id of their
	// top-level frame.
	Responsive map[string]*ResponsiveScreen `json:"responsive,omitempty"`
}

// DesignSystemMetadata is the catalogue a design system document declares:
// title, overview, tokens, text styles and components.
type DesignSystemMetadata struct {
	Title      string                       `json:"title"`
	Overview   string                       `json:"overview,omitempty"`
	Tokens     map[string]TokenMetadata     `json:"tokens,omitempty"`
	TextStyles map[string]TextStyleMetadata `json:"textStyles,omitempty"`
	Components map[string]ComponentMetadata `json:"components,omitempty"`
}

// TokenMetadata describes a design token for the catalogue: group,
// description, DTCG type, unit and rename target.
type TokenMetadata struct {
	Group       string `json:"group,omitempty"`
	Description string `json:"description,omitempty"`
	DTCGType    string `json:"dtcgType,omitempty"`
	Unit        string `json:"unit,omitempty"`
	RenamedTo   string `json:"renamedTo,omitempty"`
}

// TextStyleMetadata describes a named text style: group, description and the
// node properties it sets.
type TextStyleMetadata struct {
	Group       string            `json:"group,omitempty"`
	Description string            `json:"description,omitempty"`
	Properties  map[string]string `json:"properties"`
}

// ComponentMetadata describes a reusable component for the catalogue: group
// and description.
type ComponentMetadata struct {
	Group       string `json:"group,omitempty"`
	Description string `json:"description,omitempty"`
}

// Clone deep-copies the metadata, including the design system's maps.
func (p *BluelineMetadata) Clone() *BluelineMetadata {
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
			maps.Copy(s.Tokens, p.DesignSystem.Tokens)
		}
		if s.TextStyles != nil {
			s.TextStyles = map[string]TextStyleMetadata{}
			for name, style := range p.DesignSystem.TextStyles {
				style.Properties = maps.Clone(style.Properties)
				s.TextStyles[name] = style
			}
		}
		if s.Components != nil {
			s.Components = map[string]ComponentMetadata{}
			maps.Copy(s.Components, p.DesignSystem.Components)
		}
		c.DesignSystem = &s
	}
	if p.ComponentLibrary != nil {
		c.ComponentLibrary = p.ComponentLibrary.clone()
	}
	if p.Art != nil {
		art := *p.Art
		c.Art = &art
	}
	c.Responsive = maps.Clone(p.Responsive)
	return &c
}

// DesignSystem returns the document's declared design system metadata, or
// nil.
func (d *Document) DesignSystem() *DesignSystemMetadata {
	if d.Blueline == nil {
		return nil
	}
	return d.Blueline.DesignSystem
}

// DesignSystemAlias is the alias the design imports its design system under,
// "" when it has none attached.
func (d *Document) DesignSystemAlias() string {
	if d.Blueline == nil {
		return ""
	}
	return d.Blueline.DesignSystemAlias
}

// SystemOwner is the design system that owns the design's tokens, text styles
// and components, and the alias its references carry: the design itself when
// it is a system (alias ""), else the attached one. ok is false with neither;
// owner is nil when the attached one could not be loaded.
func (d *Document) SystemOwner() (owner *Document, alias string, ok bool) {
	if d.DesignSystem() != nil {
		return d, "", true
	}
	if alias = d.DesignSystemAlias(); alias == "" {
		return nil, "", false
	}
	if owner = d.Library(alias); owner == nil || owner.DesignSystem() == nil {
		return nil, alias, true
	}
	return owner, alias, true
}

// NewDesignSystem returns an empty document carrying a design system with the
// given title.
func NewDesignSystem(title string) *Document {
	d := NewDocument()
	d.Blueline = &BluelineMetadata{SchemaVersion: BluelineSchemaVersion, DesignSystem: &DesignSystemMetadata{Title: title}}
	return d
}

// ReadDesignSystem reads a .ble file and returns it as a design system
// document, or an error when the file is not metadata-marked.
func ReadDesignSystem(path string) (*Document, error) {
	d, err := readLibraryFile(path)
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

// readLibraryFile parses the file at path as an import would: from its open
// session's contents when it has unsaved edits, else from disk.
func readLibraryFile(path string) (*Document, error) {
	var src io.Reader
	if contents, open := openLibraryContents(path); open {
		src = bytes.NewReader(contents)
	} else {
		f, err := os.Open(path) //nolint:gosec // G304: path comes from the caller's file picker or project file
		if err != nil {
			return nil, fmt.Errorf("open %s: %w", path, err)
		}
		defer func() { _ = f.Close() }()
		src = f
	}
	return Parse(src, filepath.Dir(path))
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

// loadImports loads the document's libraries again and fails when one of
// them, or a library one imports, does not load.
func (d *Document) loadImports() error {
	if err := d.loadLibraries(map[string]bool{}); err != nil {
		return err
	}
	return d.libraryLoadError()
}

// LibraryAlias is the name a design imports the library at path under unless
// another import has taken it: its file name without the extension.
func LibraryAlias(path string) string {
	base := docpath.Title(filepath.Base(path))
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, base)
}

// importAlias is the alias d already imports path under, or a free one
// derived from the file name (base when the name has no usable characters).
func (d *Document) importAlias(path, fallback string) string {
	if alias, ok := d.importedAs(path); ok {
		return alias
	}
	base := LibraryAlias(path)
	if base == "" {
		base = fallback
	}
	return d.freeImportAlias(base)
}

// importedAs is the first alias, in name order, d imports path under.
func (d *Document) importedAs(path string) (string, bool) {
	aliases := d.ImportAliases(path)
	if len(aliases) == 0 {
		return "", false
	}
	return aliases[0], true
}

// freeImportAlias is base, or base-2, base-3 ... when that is imported.
func (d *Document) freeImportAlias(base string) string {
	used := map[string]bool{}
	for alias, path := range d.Imports {
		used[alias] = path != ""
	}
	return newUniqueNames(used).takeNumbered(base, "-")
}

// relativeImport is path relative to the document's folder. Both sides are
// canonical, so a folder reached through a symlink still yields a path that
// resolves after the project moves.
func (d *Document) relativeImport(path string) (string, error) {
	rel, err := filepath.Rel(docpath.Canonical(d.dir), path)
	if err != nil {
		return "", fmt.Errorf("make %s relative to %s: %w", path, d.dir, err)
	}
	return rel, nil
}

// ImportsPath reports whether the document imports the file at path.
func (d *Document) ImportsPath(path string) bool {
	return len(d.ImportAliases(path)) > 0
}

// UseLibrary imports a component library into the design alongside its
// design system and returns the alias, without changing the primary system.
func (w *Workspace) UseLibrary(path string) (string, error) {
	if w.Doc.dir == "" {
		return "", errors.New("save the design before using a library")
	}
	path = docpath.Canonical(path)
	lib, err := ReadDesignSystem(path)
	if err != nil {
		return "", err
	}
	if lib.ComponentLibrary() == nil {
		return "", fmt.Errorf("%s is not a component library", filepath.Base(path))
	}
	rel, err := w.Doc.relativeImport(path)
	if err != nil {
		return "", err
	}
	alias := ""
	err = w.Edit("Use library", func(current *Document) error {
		d := current.Clone()
		if d.Imports == nil {
			d.Imports = map[string]string{}
		}
		alias = d.importAlias(path, "library")
		if d.Imports[alias] == "" {
			d.Imports[alias] = filepath.ToSlash(rel)
		}
		if err := d.loadImports(); err != nil {
			return err
		}
		if err := d.Validate(); err != nil {
			return err
		}
		current.ReplaceWith(d)
		return nil
	})
	return alias, err
}

// AttachDesignSystem makes the design system at path the design's own, as one
// undo step: it imports the file relative to the saved design and sets it as
// the primary system. Tokens and components of a previous system that the new
// one also has are rebound to it. An unsaved design, a file that is not a
// design system, or a result that does not validate is an error.
func (w *Workspace) AttachDesignSystem(path string) error {
	if w.Doc.dir == "" {
		return errors.New("save the design before attaching a design system")
	}
	path = docpath.Canonical(path)
	if _, err := ReadDesignSystem(path); err != nil {
		return err
	}
	rel, err := w.Doc.relativeImport(path)
	if err != nil {
		return err
	}
	return w.Edit("Choose design system", func(current *Document) error {
		d := current.Clone()
		if d.Imports == nil {
			d.Imports = map[string]string{}
		}
		alias := d.importAlias(path, "system")
		d.Imports[alias] = filepath.ToSlash(rel)
		d.EnsureBlueline()
		previous := d.Blueline.DesignSystemAlias
		d.Blueline.DesignSystemAlias = alias
		if err := d.loadImports(); err != nil {
			return err
		}
		lib := d.Library(alias)
		if lib == nil || lib.DesignSystem() == nil {
			return fmt.Errorf("design system %s is unavailable", alias)
		}
		if previous != "" && previous != alias {
			d.moveSystemBindings(previous, alias, lib)
		}
		if err := d.Validate(); err != nil {
			return err
		}
		current.ReplaceWith(d)
		return nil
	})
}

// moveSystemBindings rebinds every "$from:token" and component instance
// "from:id" to the system imported as to when it has a token or component of
// that name. The rest stay on from, whose import is kept so they resolve.
func (d *Document) moveSystemBindings(from, to string, system *Document) {
	token := func(name string) string {
		if rest, ok := strings.CutPrefix(name, from+":"); ok && system.Variables[rest] != nil {
			return to + ":" + rest
		}
		return name
	}
	component := func(id string) string {
		if rest, ok := strings.CutPrefix(id, from+":"); ok && system.Reusable(rest) != nil {
			return to + ":" + rest
		}
		return id
	}
	d.eachStyled(func(n *Node) {
		if n.props != nil {
			n.SetProps(mapComponentRefs(MapVariableRefs(n.props, token), component).(map[string]any))
		}
	})
	for _, variable := range d.Variables {
		if variable != nil {
			variable.Value = MapVariableRefs(variable.Value, token)
		}
	}
}

// SystemBindings lists the distinct tokens ("$alias:token") and components
// ("alias:id") of the system imported as alias that the design still uses.
func (d *Document) SystemBindings(alias string) []string {
	seen := map[string]bool{}
	token := func(name string) {
		if strings.HasPrefix(name, alias+":") {
			seen["$"+name] = true
		}
	}
	d.eachStyled(func(n *Node) {
		eachVariableRef(n.props, token)
		anyComponentRef(n.props, func(id string) bool {
			if strings.HasPrefix(id, alias+":") {
				seen[id] = true
			}
			return false
		})
	})
	for _, variable := range d.Variables {
		if variable != nil {
			eachVariableRef(variable.Value, token)
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// ReloadLibraries reads the document's imported libraries from disk again. It
// keeps the libraries already loaded when one of the new ones fails to load or
// the document does not validate against them.
func (d *Document) ReloadLibraries() error {
	candidate := d.Clone()
	if err := candidate.loadImports(); err != nil {
		return err
	}
	if err := candidate.Validate(); err != nil {
		return err
	}
	d.libs, d.libErrs = candidate.libs, candidate.libErrs
	d.touch()
	return nil
}

// DependsOnSystem reports whether the document imports the design system file
// at path, directly or through another library.
func (d *Document) DependsOnSystem(path string) bool {
	if d.ImportsPath(path) {
		return true
	}
	for _, alias := range sortedKeys(d.Imports) {
		if library := d.Library(alias); library != nil && library.DependsOnSystem(path) {
			return true
		}
	}
	return false
}

// CatalogueTextField is one property a catalogue text style token can bind:
// the node property, its token suffix, label, token kind and default value.
type CatalogueTextField struct {
	Property, Suffix, Label, Kind string
	Value                         any
}

// CatalogueTextFields lists the properties a catalogue text style creates
// tokens for.
var CatalogueTextFields = []CatalogueTextField{
	{"fontFamily", "family", "Font family", "string", "Inter"},
	{"fontSize", "size", "Font size", "number", 16.},
	{"fontWeight", "weight", "Font weight", "number", 400.},
	{"letterSpacing", "tracking", "Letter spacing", "number", 0.},
	{"fill", "color", "Text color", "color", "#202430"},
	{"fontStyle", "style", "Font style", "string", "normal"},
}

// AddCatalogueTextStyle creates the tokens and text style for name in the
// document's design system.
func (d *Document) AddCatalogueTextStyle(name string) error {
	name = strings.TrimSpace(name)
	if !ValidTokenName(name) {
		return errors.New("text style name must not contain $ or : characters")
	}
	system := d.DesignSystem()
	if system == nil {
		return errors.New("open a design system to add a text style")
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

// CatalogueTextTokenMetadata returns the token metadata for a catalogue text
// style property.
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
	node = node.Clone()
	node.ID = "__catalogue_preview"
	for source.FindLocal(node.ID) != nil {
		node.ID += "_"
	}
	return &Document{
		Version: source.Version, Themes: source.Themes, Imports: source.Imports, Variables: source.Variables,
		Children: append(slices.Clone(source.Children), node), Blueline: source.Blueline,
		dir: source.dir, libs: source.libs, libErrs: source.libErrs,
		ThemeOverride: maps.Clone(theme), FrameThemes: source.FrameThemes,
	}
}

// libraryUsers names the nodes that use the library imported as alias: its
// component instances, wherever a ref or a descendant override names it, and
// its tokens.
func (d *Document) libraryUsers(alias string) []string {
	var users []string
	ours := func(name string) bool { return strings.HasPrefix(name, alias+":") }
	d.EachNode(func(n *Node) bool {
		if ours(n.RefID()) || AnyVariableRef(n.props, ours) || anyComponentRef(n.props["descendants"], ours) {
			users = append(users, n.Name())
		}
		return true
	})
	overrides, _ := d.overrideNodes()
	for _, n := range overrides {
		if AnyVariableRef(n.props, ours) {
			users = append(users, n.parent.Name())
		}
	}
	return users
}

// StopUsingLibrary removes the design's import of the library at path. It
// refuses, naming them, while instances or tokens of the library remain.
func (w *Workspace) StopUsingLibrary(path string) error {
	aliases := w.Doc.ImportAliases(path)
	if len(aliases) == 0 {
		return errors.New("this design does not use that library")
	}
	for _, alias := range aliases {
		if w.Doc.DesignSystemAlias() == alias {
			return errors.New("that is the design's design system; change it instead")
		}
		if users := w.Doc.libraryUsers(alias); len(users) > 0 {
			return fmt.Errorf("still used by %s; remove those first", strings.Join(textfmt.Elide(users, 5, "and %d more"), ", "))
		}
	}
	return w.Edit("Stop using library", func(d *Document) error {
		for _, alias := range aliases {
			delete(d.Imports, alias)
		}
		return d.ReloadLibraries()
	})
}
