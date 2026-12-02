package toolhost

// icons_iconify.go coordinates session Iconify loading for agent tools. The
// load plan and the rendering/checking that use session state stay on the UI
// thread; only the network fetch runs in the off-UI tool body.

import (
	"blueline/internal/session"

	"github.com/auron-labs/mygo-framework/v2/errorreport"
)

func (c *toolCall) loadIconifyIcons(s *session.Session) {
	var fetch, arrived func()
	c.env.OnMain(func() { fetch, arrived = s.IconifyLoad() })
	if fetch == nil {
		return
	}
	fetch()
	if arrived != nil {
		c.env.OnMain(arrived)
	}
}

// startIconifyLoad starts loading without blocking a UI-thread execute call.
// Headless hosts have no separate UI thread and load synchronously instead.
func (c *toolCall) startIconifyLoad(s *session.Session) {
	if c.headless() {
		s.LoadMissingIconifyIcons()
		return
	}
	fetch, arrived := s.IconifyLoad()
	if fetch == nil {
		return
	}
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("toolCall.startIconifyLoad", "toolhost")
		fetch()
		if arrived != nil {
			c.env.OnMain(arrived)
		}
	}()
}
