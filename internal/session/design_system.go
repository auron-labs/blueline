package session

import (
	"fmt"
	"maquette/internal/render"
)

func (s *Session) ReloadLibraries() error {
	if err := s.Doc.ReloadLibraries(); err != nil {
		s.LibraryError = fmt.Sprintf("Reload failed: %s. Showing the last loaded version, if available.", err)
		s.Status = s.LibraryError
		s.Redraw()
		return err
	}
	s.LibraryError = ""
	s.Status = "Libraries reloaded"
	s.images = render.NewImageCache()
	s.InvalidateLayout()
	s.Redraw()
	return nil
}
