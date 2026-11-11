package mqt

// library_context.go: the component libraries a design imports, in the compact
// form the Agent and MCP receive next to the design-system context.

// maxContextComponents caps a library's listed components so a large kit stays
// compact; ComponentCount always has the full number.
const maxContextComponents = 60

// LibraryContext describes one component library a design imports.
type LibraryContext struct {
	Alias          string                 `json:"alias"`
	Name           string                 `json:"name"`
	Description    string                 `json:"description,omitempty"`
	Revision       int                    `json:"revision"`
	Contract       []LibraryContractState `json:"contract,omitempty"`
	ComponentCount int                    `json:"componentCount"`
	// Components are placed as {ref: ID}; ID is qualified with the alias.
	Components []LibraryComponent `json:"components,omitempty"`
}

// LibraryContractState is one contract token and what it is bound to now.
type LibraryContractState struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Description string `json:"description,omitempty"`
	// Value is the token's current value: "$acme:brand" while bound to a design
	// system, else the library default.
	Value any  `json:"value"`
	Bound bool `json:"bound"`
	// Issue says why a binding will not resolve as intended.
	Issue string `json:"issue,omitempty"`
}

// LibraryComponent is a reusable component of an imported library.
type LibraryComponent struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ContractState lists the library's contract tokens with their current
// binding. d must be the library's document.
func (d *Document) ContractState() []LibraryContractState {
	lib := d.ComponentLibrary()
	if lib == nil {
		return nil
	}
	states := make([]LibraryContractState, 0, len(lib.Contract))
	for _, token := range lib.Contract {
		state := LibraryContractState{Name: token.Name, Type: token.Type, Description: token.Description}
		if v := d.Variables[token.Name]; v != nil {
			state.Value = v.Value
		}
		_, state.Bound = lib.Bindings[token.Name]
		state.Issue = d.BindingIssue(token.Name)
		states = append(states, state)
	}
	return states
}

// LibraryContexts lists the component libraries d imports, sorted by alias.
// A design that imports none, and a library itself, have none.
func (d *Document) LibraryContexts() []LibraryContext {
	if d.ComponentLibrary() != nil {
		return nil
	}
	var out []LibraryContext
	for _, alias := range sortedKeys(d.Imports) {
		library := d.Library(alias)
		if library == nil || library.ComponentLibrary() == nil {
			continue
		}
		meta := library.ComponentLibrary()
		context := LibraryContext{
			Alias: alias, Name: meta.Name, Description: meta.Description, Revision: meta.Revision,
			Contract: library.ContractState(),
		}
		for _, node := range library.Components() {
			context.ComponentCount++
			if len(context.Components) < maxContextComponents {
				context.Components = append(context.Components, LibraryComponent{ID: alias + ":" + node.ID, Name: node.Label()})
			}
		}
		out = append(out, context)
	}
	return out
}
