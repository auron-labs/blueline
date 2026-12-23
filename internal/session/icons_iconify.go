package session

import (
	"blueline/internal/icons"
)

// LoadMissingIconifyIcons loads the design's Iconify artwork, completing
// before it returns. It is suitable for command-line and headless paths.
func (s *Session) LoadMissingIconifyIcons() {
	if fetch, arrived := s.IconifyLoad(); fetch != nil {
		fetch()
		arrived()
	}
}

// IconifyLoad reads the design's cached Iconify artwork and returns the steps
// that fetch and then apply the rest, or nil when nothing needs the network.
// Reading the layout and cache is synchronous; fetch must run off the UI
// thread and arrived back on it.
func (s *Session) IconifyLoad() (fetch, arrived func()) {
	s.Layout()
	return s.IconifyNamesLoad(s.iconifyIcons)
}

// IconifyNamesLoad is IconifyLoad for valid Iconify names the design need not
// use, such as icon search results.
func (s *Session) IconifyNamesLoad(names []string) (fetch, arrived func()) {
	load, cached := icons.LoadIconify(names)
	if cached {
		s.InvalidateLayout()
		s.Redraw()
	}
	if load == nil {
		return nil, nil
	}
	var err error
	fetch = func() { err = load() }
	arrived = func() {
		// Ready, missing and failed are all check states; even a failure replaces
		// "still loading" in findings and inspector copy.
		s.InvalidateLayout()
		s.Redraw()
		if err != nil {
			s.Status = "Could not load Iconify icons: " + err.Error()
			s.Redraw()
		}
	}
	return fetch, arrived
}
