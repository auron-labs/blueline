package toolhost

import "maquette/internal/session"

// RefreshSystemConsumers reloads the design systems that every open design but
// source takes from the system saved at path. It runs on the UI owner, like
// native document callbacks.
func (h *Host) RefreshSystemConsumers(path string, source *session.Session) {
	for _, consumer := range h.sessions {
		if consumer != source && consumer.Doc.DependsOnSystem(path) {
			// A failed reload is shown in that design's status.
			_ = consumer.ReloadLibraries()
		}
	}
}
