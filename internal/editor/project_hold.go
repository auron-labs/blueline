package editor

import (
	"fmt"
	"sync"
)

// Blueline works on a project in one place at a time. The window holds a
// project while it has one of its designs open, and lets go when the last
// closes; a design that would open in a project another session holds is
// refused.

// projectHolds release the projects the window holds, by key.
type projectHolds struct {
	mu      sync.Mutex
	release map[string]func()
}

// holdProject takes the project at key, "" for a design outside every project,
// unless the window holds it already.
func (sh *shell) holdProject(key string) error {
	h := &sh.holds
	h.mu.Lock()
	defer h.mu.Unlock()
	if key == "" || h.release[key] != nil {
		return nil
	}
	release, err := lockProject(key)
	if err != nil {
		return err
	}
	if h.release == nil {
		h.release = map[string]func(){}
	}
	h.release[key] = release
	return nil
}

// letGoOfProject releases the project at key unless the window has one of its
// designs open. Main thread only.
func (sh *shell) letGoOfProject(key string) {
	if sh.window != nil {
		if s := sh.window.space(key); s != nil && len(s.editors) > 0 {
			return
		}
	}
	h := &sh.holds
	h.mu.Lock()
	release := h.release[key]
	delete(h.release, key)
	h.mu.Unlock()
	if release != nil {
		release()
	}
}

// holdsProject reports whether the window holds the project at key.
func (sh *shell) holdsProject(key string) bool {
	h := &sh.holds
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.release[key] != nil
}

// openHeld opens the design at path in the window, holding its project for
// it: a design that does not open lets go of a project it alone held. A
// design that cannot be read is offered for repair first.
func (sh *shell) openHeld(path string) (documentHandle, error) {
	key, _ := workspaceFor(path)
	if err := sh.holdProject(key); err != nil {
		return nil, err
	}
	doc, err := sh.docs.Open(path)
	if err != nil {
		if err = offerRepair(path, err); err == nil {
			doc, err = sh.docs.Open(path)
		}
		if err != nil {
			sh.letGoOfProject(key)
			return nil, fmt.Errorf("open design %s: %w", path, err)
		}
	}
	return doc, nil
}
