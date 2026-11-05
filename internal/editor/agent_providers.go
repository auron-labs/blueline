package editor

import (
	"penpoc/internal/agent"
)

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

func (a *editorApp) refreshAgentProviders() {
	p, win := &a.agent, a.win
	if win == nil || p.closed || p.discovering || p.running {
		return
	}
	p.discovering = true
	go func() {
		providers, err := agent.DetectProviders()
		win.Update(func() {
			if !p.closed {
				p.setProviders(providers, err)
			}
		})
	}()
}
