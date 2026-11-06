package editor

import (
	"context"
	"log"
	"slices"

	"penpoc/internal/agent"
	"penpoc/internal/errreport"
)

// agentChoice is the model and effort chosen for one provider; empty means
// the provider's default.
type agentChoice struct {
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}

func (p *agentPanel) selectedProvider() (agent.Provider, bool) {
	for _, provider := range p.providers {
		if provider.Name == p.provider {
			return provider, true
		}
	}
	return agent.Provider{}, false
}

func (p *agentPanel) setProviders(providers []agent.Provider, err error) {
	p.providers, p.discovering = providers, false
	p.discoveryNotice = ""
	if err != nil {
		errreport.Capture(err)
		p.discoveryNotice = err.Error()
	} else if len(providers) == 0 {
		p.discoveryNotice = "No supported local agents found. Install an ACP harness or adapter, sign in with its CLI, then refresh."
	}
	if _, ok := p.selectedProvider(); !ok {
		p.provider = ""
		if len(providers) > 0 {
			p.provider = providers[0].Name
		}
	}
}

// selection resolves the chosen model and effort against what the provider
// offers, falling back to its defaults. Both are empty for a provider that
// exposes none.
func (p *agentPanel) selection() (model, effort string) {
	choice := appPrefs.AgentChoices[p.provider]
	hasChoice := func(choices []agent.Choice, id string) bool {
		return slices.ContainsFunc(choices, func(c agent.Choice) bool { return c.ID == id })
	}
	model = p.options.DefaultModel
	if hasChoice(p.options.Models, choice.Model) {
		model = choice.Model
	}
	efforts := p.options.EffortsFor(model)
	effort = efforts.Default
	if hasChoice(efforts.Choices, choice.Effort) {
		effort = choice.Effort
	}
	return model, effort
}

// choose records the model or effort picked by its display name.
func (p *agentPanel) choose(choices []agent.Choice, name string, set func(*agentChoice, string)) {
	for _, c := range choices {
		if c.Name == name {
			choice := appPrefs.AgentChoices[p.provider]
			set(&choice, c.ID)
			if appPrefs.AgentChoices == nil {
				appPrefs.AgentChoices = map[string]agentChoice{}
			}
			appPrefs.AgentChoices[p.provider] = choice
			appPrefs.save()
			return
		}
	}
}

func choiceName(choices []agent.Choice, id string) string {
	for _, c := range choices {
		if c.ID == id {
			return c.Name
		}
	}
	return ""
}

func choiceNames(choices []agent.Choice) []string {
	names := make([]string, len(choices))
	for i, c := range choices {
		names[i] = c.Name
	}
	return names
}

// loadAgentOptions asks the selected provider for its models and efforts,
// once per selection. A provider that cannot say simply shows no selectors.
func (a *editorApp) loadAgentOptions() {
	p, win := &a.agent, a.win
	provider, ok := p.selectedProvider()
	if !ok || win == nil || p.closed || p.optionsFor == p.provider {
		return
	}
	name := p.provider
	p.optionsFor, p.options = name, agent.Options{}
	dir := a.agentWorkDir()
	go func() {
		defer errreport.Recover()
		options, err := provider.Options(context.Background(), dir)
		if err != nil {
			log.Printf("agent: options for %s: %v", name, err)
		}
		win.Update(func() {
			if !p.closed && p.optionsFor == name {
				p.options = options
			}
		})
	}()
}

func (a *editorApp) refreshAgentProviders() {
	p, win := &a.agent, a.win
	if win == nil || p.closed || p.discovering || p.running {
		return
	}
	p.discovering = true
	go func() {
		defer errreport.Recover()
		providers, err := agent.DetectProviders()
		win.Update(func() {
			if !p.closed {
				p.setProviders(providers, err)
				p.optionsFor = ""
				a.loadAgentOptions()
			}
		})
	}()
}
