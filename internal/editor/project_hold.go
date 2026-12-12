package editor

import "sync"

// Blueline works on a project in one place at a time. The window holds a
// project while it has one of its designs open, and lets go when the last
// closes; a design that would open in a project another session holds is
// refused.

var (
	holdsMu sync.Mutex
	// holds release the projects the window holds, by key.
	holds = map[string]func(){}
)

// holdProject takes the project at key, "" for a design outside every project,
// unless the window holds it already.
func holdProject(key string) error {
	holdsMu.Lock()
	defer holdsMu.Unlock()
	if key == "" || holds[key] != nil {
		return nil
	}
	release, err := lockProject(key)
	if err != nil {
		return err
	}
	holds[key] = release
	return nil
}

// letGoOfProject releases the project at key unless the window has one of its
// designs open. Main thread only.
func letGoOfProject(key string) {
	if appWindow != nil {
		if s := appWindow.space(key); s != nil && len(s.editors) > 0 {
			return
		}
	}
	holdsMu.Lock()
	release := holds[key]
	delete(holds, key)
	holdsMu.Unlock()
	if release != nil {
		release()
	}
}
