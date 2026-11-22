//go:build !unix

package webapp

import "os"

func fileIdentity(os.FileInfo) (dev, ino, nlink uint64) { return 0, 0, 1 }
