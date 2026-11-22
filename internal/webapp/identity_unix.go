//go:build unix

package webapp

import (
	"os"
	"syscall"
)

// fileIdentity is what tells files apart: os.SameFile compares the device and
// inode, and the number of links decides how a design is saved.
func fileIdentity(info os.FileInfo) (dev, ino, nlink uint64) {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		//nolint:unconvert // the fields' types differ between systems
		return uint64(st.Dev), uint64(st.Ino), uint64(st.Nlink)
	}
	return 0, 0, 1
}
