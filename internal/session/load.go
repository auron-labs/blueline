package session

import "blueline/internal/designfile"

// Load loads the design at path into a session with the fonts and Iconify
// icons it uses, so it renders and measures as it does in the app.
func Load(path string) (*Session, error) {
	d, err := designfile.Load(path)
	if err != nil {
		return nil, err
	}
	s := New(d)
	s.LoadMissingFonts()
	s.LoadMissingIconifyIcons()
	return s, nil
}
