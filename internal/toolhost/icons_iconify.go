package toolhost

// icons_iconify.go coordinates session font and Iconify loading for agent tools. The
// load plan and the rendering/checking that use session state stay on the UI
// thread; only the network fetch runs in the off-UI tool body.

import (
	"blueline/internal/session"

	"github.com/auron-labs/mygo/framework/errorreport"
)

// loadRemoteAssets loads the fonts and icons the design needs before it is
// rendered or checked.
func (c *toolCall) loadRemoteAssets(s *session.Session) {
	for _, load := range []func() (func(), func()){s.MissingFontLoad, s.IconifyLoad} {
		var fetch, arrived func()
		c.env.OnMain(func() { fetch, arrived = load() })
		if fetch == nil {
			continue
		}
		fetch()
		if arrived != nil {
			c.env.OnMain(arrived)
		}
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
