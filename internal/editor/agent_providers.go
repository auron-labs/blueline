package editor

import (
	"blueline/internal/agent"
	"context"
	"fmt"
	"log/slog"
	"slices"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/framework/logging"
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

func (p *agentPanel) setProviders(prefs *prefs, providers []agent.Provider, err error) {
	p.providers, p.discovering = providers, false
	p.discoveryNotice = ""
	switch {
	case err != nil:
		logging.ReportUnexpected(context.Background(), slog.Default(), "agentPanel.setProviders", "editor", err)
		p.discoveryNotice = err.Error()
	case len(providers) == 0 && inBrowser:
		p.discoveryNotice = "No supported agents found on the computer serving Blueline. Install an ACP harness or adapter there, sign in with its CLI, then refresh."
	case len(providers) == 0:
		p.discoveryNotice = "No supported local agents found. Install an ACP harness or adapter, sign in with its CLI, then refresh."
	}
	// Saved choices of a Claude adapter move to the native provider that replaces it.
	p.provider = agent.CurrentProviderName(p.provider, providers)
	prefs.DefaultAgent = agent.CurrentProviderName(prefs.DefaultAgent, providers)
	if _, ok := p.selectedProvider(); !ok {
		p.provider = ""
		if len(providers) > 0 {
			p.provider = providers[0].Name
		}
		if slices.ContainsFunc(providers, func(provider agent.Provider) bool { return provider.Name == prefs.DefaultAgent }) {
			p.provider = prefs.DefaultAgent
		}
	}
}

func hasChoice(choices []agent.Choice, id string) bool {
	return slices.ContainsFunc(choices, func(c agent.Choice) bool { return c.ID == id })
}

// chosenEffort is the effort the person picked for model, or "" when they
// left it to the provider's default or the provider does not offer it.
func (p *agentPanel) chosenEffort(prefs *prefs, model string) string {
	effort := prefs.AgentChoices[p.provider].Effort
	if hasChoice(p.options.EffortsFor(model).Choices, effort) {
		return effort
	}
	return ""
}

// selection resolves the chosen model and effort against what the provider
// offers, falling back to its defaults. Both are empty for a provider that
// exposes none.
func (p *agentPanel) selection(prefs *prefs) (model, effort string) {
	model = p.options.DefaultModel
	if choice := prefs.AgentChoices[p.provider].Model; hasChoice(p.options.Models, choice) {
		model = choice
	}
	effort = p.options.EffortsFor(model).Default
	if chosen := p.chosenEffort(prefs, model); chosen != "" {
		effort = chosen
	}
	return model, effort
}

// update changes and saves the choice made for the selected provider.
func (p *agentPanel) update(prefs *prefs, set func(*agentChoice)) {
	choice := prefs.AgentChoices[p.provider]
	before := choice
	set(&choice)
	if choice != before {
		p.endSession()
	}
	if prefs.AgentChoices == nil {
		prefs.AgentChoices = map[string]agentChoice{}
	}
	prefs.AgentChoices[p.provider] = choice
	prefs.save()
}

func (p *agentPanel) choose(prefs *prefs, choices []agent.Choice, name string, set func(*agentChoice, string)) {
	for _, c := range choices {
		if c.Name == name {
			p.update(prefs, func(choice *agentChoice) { set(choice, c.ID) })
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

func providerNames(providers []agent.Provider) []string {
	names := make([]string, len(providers))
	for i, p := range providers {
		names[i] = p.Name
	}
	return names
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
func (a *editorApp) loadAgentOptions() { a.panel().loadOptions(a.win, a.agentWorkDir) }

func (a *editorApp) refreshAgentProviders() {
	a.panel().refreshProviders(a.cv.sh.prefs, a.win, a.agentWorkDir)
}

func (p *agentPanel) loadOptions(win *mygo.Window, workDir func() string) {
	provider, ok := p.selectedProvider()
	if !ok || win == nil || p.closed || p.optionsFor == p.provider {
		return
	}
	name := p.provider
	p.optionsFor, p.options, p.loadingOptions = name, agent.Options{}, true
	dir := workDir()
	inBackground(onWindow(win), "agentPanel.loadOptions", func() func() {
		options, err := agentOptions(context.Background(), provider, dir)
		if err != nil {
			logging.ReportUnexpected(context.Background(), slog.Default(), "agentPanel.loadOptions", "editor", fmt.Errorf("agent: options for %s: %w", name, err))
		}
		return func() {
			if !p.closed && p.optionsFor == name {
				p.options, p.loadingOptions = options, false
			}
		}
	})
}

func (p *agentPanel) refreshProviders(prefs *prefs, win *mygo.Window, workDir func() string) {
	if win == nil || p.closed || p.discovering || p.running {
		return
	}
	p.discovering = true
	inBackground(onWindow(win), "agentPanel.refreshProviders", func() func() {
		providers, err := detectAgents()
		return func() {
			if !p.closed {
				p.setProviders(prefs, providers, err)
				p.optionsFor = ""
				p.loadOptions(win, workDir)
			}
		}
	})
}
