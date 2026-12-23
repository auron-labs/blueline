package webapp

import (
	"blueline/internal/appdata"
	"blueline/internal/atomicfile"
	"blueline/internal/docpath"
	"blueline/internal/httpjson"
	"blueline/internal/projects"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"syscall"
	"time"
)

// The flags of opening a file, numbered as Node.js numbers them on Linux.
// client.js gets them from the page and hands them to Go's js/wasm port as
// its fs.constants, so the editor's calls arrive numbered this way.
const (
	jsWRONLY    = 1
	jsRDWR      = 2
	jsCREAT     = 64
	jsEXCL      = 128
	jsTRUNC     = 512
	jsAPPEND    = 1024
	jsDIRECTORY = 65536
)

// fsConstants are the numbers client.js reads files' flags and modes by.
var fsConstants = map[string]int{
	"O_WRONLY": jsWRONLY, "O_RDWR": jsRDWR, "O_CREAT": jsCREAT, "O_EXCL": jsEXCL,
	"O_TRUNC": jsTRUNC, "O_APPEND": jsAPPEND, "O_DIRECTORY": jsDIRECTORY,
	"S_IFMT": syscall.S_IFMT, "S_IFDIR": syscall.S_IFDIR,
}

// mygoSibling matches the file mygo writes a document into before swapping
// it in for the document, a swap it cannot make in browsers (its
// Backend.ReplaceFile is unsupported in js/wasm). Refusing to create it makes
// mygo write the document in place instead, which writeFile makes atomic.
var mygoSibling = regexp.MustCompile(`^\.(.+)\.[A-Z2-7]{8}\.tmp$`)

// projectsTTL is how long the list of registered projects is reused.
const projectsTTL = 2 * time.Second

// fileRoots are the folders browsers may read and write: Blueline's per-user
// and cache folders, their temporary folder and the registered projects.
type fileRoots struct {
	fixed []string

	mu       sync.Mutex
	projects []string
	loaded   time.Time
}

func newFileRoots(tmp string) (*fileRoots, error) {
	data, err := appdata.Dir()
	if err != nil {
		return nil, fmt.Errorf("find Blueline's folder: %w", err)
	}
	cache, err := appdata.CacheDir()
	if err != nil {
		return nil, err
	}
	// Calls go through an os.Root opened on their root, so the roots must
	// exist even before the editor first writes to them.
	r := &fileRoots{}
	for _, dir := range []string{data, cache, tmp} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("make %s: %w", dir, err)
		}
		r.fixed = append(r.fixed, docpath.Canonical(dir))
	}
	return r, nil
}

// projectRoots are the canonical folders of the registered projects. The
// slice is never changed once returned.
func (r *fileRoots) projectRoots() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if time.Since(r.loaded) < projectsTTL {
		return r.projects
	}
	registered, err := projects.Load()
	if err != nil {
		// Keep the last list: the file may be mid-write.
		return r.projects
	}
	roots := make([]string, len(registered))
	for i, p := range registered {
		roots[i] = docpath.Canonical(p.Path)
	}
	r.projects, r.loaded = roots, time.Now()
	return roots
}

func (r *fileRoots) isProject(root string) bool {
	return slices.Contains(r.projectRoots(), root)
}

// locate finds the root that holds resolved, a path with its links resolved,
// and resolved's path inside it.
func (r *fileRoots) locate(resolved string) (root, rel string, ok bool) {
	for _, root := range slices.Concat(r.fixed, r.projectRoots()) {
		if rel, err := filepath.Rel(root, resolved); err == nil && filepath.IsLocal(rel) {
			return root, rel, true
		}
	}
	return "", "", false
}

// allows reports whether path, with its links resolved, is in one of the
// roots.
func (r *fileRoots) allows(path string) bool {
	_, _, ok := r.locate(docpath.Canonical(path))
	return ok
}

// leadsTo reports whether path is a folder on the way to one of the roots,
// which may be inspected though not read: Go looks at each folder of a path to
// resolve its links, and at a missing folder's parents to create it.
func (r *fileRoots) leadsTo(path string) bool {
	return slices.ContainsFunc(slices.Concat(r.fixed, r.projectRoots()), func(root string) bool {
		rel, err := filepath.Rel(path, root)
		return err == nil && filepath.IsLocal(rel)
	})
}

// fsArgs are the arguments of a filesystem call from client.js.
type fsArgs struct {
	Path   string  `json:"path"`
	To     string  `json:"to"`
	Target string  `json:"target"`
	Flags  int     `json:"flags"`
	Mode   uint32  `json:"mode"`
	Size   int64   `json:"size"`
	Atime  float64 `json:"atime"`
	Mtime  float64 `json:"mtime"`
}

// fs runs one of Go's filesystem calls for a tab. Errors go back as the
// codes Node.js uses, which Go's js/wasm port understands.
func (s *Server) fs(w http.ResponseWriter, r *http.Request, _ *session) {
	var a fsArgs
	if err := args(r, &a); err != nil {
		httpjson.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	op := r.PathValue("op")
	result, data, err := s.fsCall(op, a, r.Body)
	if err != nil {
		writeResult(w, map[string]string{"error": errCode(err)}, nil)
		return
	}
	writeResult(w, result, data)
}

var errOutside = fs.ErrPermission

// followsLinks are the calls that act on what a path's last link leads to;
// the rest act on the link itself.
var followsLinks = map[string]bool{
	"open": true, "write": true, "stat": true, "readdir": true, "chmod": true, "truncate": true, "utimes": true,
}

// place is where a call's path is: in which root, and where inside it.
type place struct{ root, rel string }

// placeOf finds where path is. The roots are checked on resolved paths, which
// may be out of date by the time the call runs, so every call then goes
// through an os.Root that keeps it inside the root it was checked against.
func (s *Server) placeOf(path string, follow bool) (place, bool) {
	resolved := filepath.Join(docpath.Canonical(filepath.Dir(path)), filepath.Base(path))
	if follow {
		resolved = docpath.Canonical(path)
	}
	root, rel, ok := s.files.locate(resolved)
	return place{root, rel}, ok
}

//nolint:wrapcheck // the error's errno goes back to the browser as is
func (s *Server) fsCall(op string, a fsArgs, body io.Reader) (any, []byte, error) {
	path := filepath.Clean(a.Path)
	if !filepath.IsAbs(path) {
		return nil, nil, syscall.EINVAL
	}
	at, ok := s.placeOf(path, followsLinks[op])
	if !ok {
		if (op == "stat" || op == "lstat" || op == "readlink") && s.files.leadsTo(path) {
			return inspect(op, path)
		}
		return nil, nil, errOutside
	}
	// A hard link to a file outside the roots would expose it. A symbolic
	// link is held to the same rule, so no link made here leads out of them.
	if a.Target != "" {
		target := a.Target
		if op == "symlink" && !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(path), target)
		}
		if !filepath.IsAbs(target) || !s.files.allows(filepath.Clean(target)) {
			return nil, nil, errOutside
		}
	}
	root, err := os.OpenRoot(at.root)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = root.Close() }()
	name := at.rel
	switch op {
	case "open":
		return openFile(root, name, a.Flags, os.FileMode(a.Mode&0o777))
	case "write":
		info, err := writeFile(root, name, os.FileMode(a.Mode&0o777), body)
		if err != nil {
			return nil, nil, err
		}
		return map[string]any{"stat": statOf(info)}, nil, nil
	case "stat", "lstat":
		stat := root.Stat
		if op == "lstat" {
			stat = root.Lstat
		}
		info, err := stat(name)
		if err != nil {
			return nil, nil, err
		}
		return map[string]any{"stat": statOf(info)}, nil, nil
	case "readdir":
		names, err := readdir(root, name)
		return map[string]any{"names": names}, nil, err
	case "readlink":
		target, err := root.Readlink(name)
		return map[string]any{"target": target}, nil, err
	case "rename", "link":
		// Both paths must be in one root, as both must be on one volume.
		other := filepath.Clean(a.To)
		if op == "link" {
			other = filepath.Clean(a.Target)
		}
		to, ok := s.placeOf(other, false)
		if !ok {
			return nil, nil, errOutside
		}
		if to.root != at.root {
			return nil, nil, syscall.EXDEV
		}
		if op == "link" {
			return map[string]any{}, nil, root.Link(to.rel, name)
		}
		return map[string]any{}, nil, root.Rename(name, to.rel)
	}
	return map[string]any{}, nil, change(root, op, name, a)
}

// inspect looks at a folder on the way to a root, which no root holds.
//
//nolint:wrapcheck // the error's errno goes back to the browser as is
func inspect(op, path string) (any, []byte, error) {
	if op == "readlink" {
		target, err := os.Readlink(path)
		return map[string]any{"target": target}, nil, err
	}
	stat := os.Stat
	if op == "lstat" {
		stat = os.Lstat
	}
	info, err := stat(path)
	if err != nil {
		return nil, nil, err
	}
	return map[string]any{"stat": statOf(info)}, nil, nil
}

func readdir(root *os.Root, name string) ([]string, error) {
	dir, err := root.Open(name)
	if err != nil {
		return nil, err //nolint:wrapcheck // the error's errno goes back to the browser as is
	}
	defer func() { _ = dir.Close() }()
	names, err := dir.Readdirnames(-1)
	slices.Sort(names)
	return names, err //nolint:wrapcheck // the error's errno goes back to the browser as is
}

// change runs a call that only changes the filesystem.
//
//nolint:wrapcheck // the error's errno goes back to the browser as is
func change(root *os.Root, op, name string, a fsArgs) error {
	switch op {
	case "mkdir":
		return root.Mkdir(name, os.FileMode(a.Mode&0o777))
	case "rmdir", "unlink":
		info, err := root.Lstat(name)
		if err != nil {
			return err
		}
		if op == "rmdir" && !info.IsDir() {
			return syscall.ENOTDIR
		}
		if op == "unlink" && info.IsDir() {
			return syscall.EISDIR
		}
		return root.Remove(name)
	case "symlink":
		return root.Symlink(a.Target, name)
	case "chmod":
		return root.Chmod(name, os.FileMode(a.Mode&0o7777))
	case "truncate":
		f, err := root.OpenFile(name, os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		err = f.Truncate(a.Size)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return err
	case "utimes":
		return root.Chtimes(name, seconds(a.Atime), seconds(a.Mtime))
	}
	return syscall.ENOSYS
}

func seconds(s float64) time.Time {
	return time.Unix(0, int64(s*float64(time.Second)))
}

// openFile opens a file as client.js does: it creates the file if asked,
// and returns its contents unless the open truncates it. Writes come back
// whole through writeFile.
//
//nolint:wrapcheck // the error's errno goes back to the browser as is
func openFile(root *os.Root, name string, flags int, mode os.FileMode) (any, []byte, error) {
	if flags&jsCREAT != 0 && flags&jsEXCL != 0 {
		if m := mygoSibling.FindStringSubmatch(filepath.Base(name)); m != nil {
			if _, err := root.Stat(filepath.Join(filepath.Dir(name), m[1])); err == nil {
				return nil, nil, fs.ErrPermission
			}
		}
	}
	if flags&jsCREAT != 0 {
		create := os.O_CREATE | os.O_WRONLY
		if flags&jsEXCL != 0 {
			create |= os.O_EXCL
		}
		f, err := root.OpenFile(name, create, mode)
		if err != nil {
			return nil, nil, err
		}
		if err := f.Close(); err != nil {
			return nil, nil, err
		}
	}
	info, err := root.Stat(name)
	if err != nil {
		return nil, nil, err
	}
	writable := flags&(jsWRONLY|jsRDWR) != 0
	result := map[string]any{"stat": statOf(info)}
	switch {
	case info.IsDir():
		if writable {
			return nil, nil, syscall.EISDIR
		}
		return result, nil, nil
	case flags&jsDIRECTORY != 0:
		return nil, nil, syscall.ENOTDIR
	case flags&jsTRUNC != 0 && writable:
		return result, nil, nil
	}
	data, err := root.ReadFile(name)
	if err != nil {
		return nil, nil, err
	}
	return result, data, nil
}

// writeFile replaces the file at name, which placeOf has followed through its
// links, with the request's body, keeping the file's permissions; a new file
// gets mode.
//
//nolint:wrapcheck // the error's errno goes back to the browser as is
func writeFile(root *os.Root, name string, mode os.FileMode, body io.Reader) (os.FileInfo, error) {
	if mode == 0 {
		mode = 0o644
	}
	data, err := io.ReadAll(body)
	if err != nil {
		return nil, fmt.Errorf("read the contents: %w", err)
	}
	if err := atomicfile.WriteFileIn(root, name, data, mode); err != nil {
		return nil, err
	}
	return root.Stat(name)
}

// statOf describes a file as Node.js does, which Go's js/wasm port reads.
func statOf(info os.FileInfo) map[string]any {
	m := info.Mode()
	mode := uint32(m.Perm())
	switch {
	case m.IsDir():
		mode |= syscall.S_IFDIR
	case m&fs.ModeSymlink != 0:
		mode |= syscall.S_IFLNK
	case m&fs.ModeNamedPipe != 0:
		mode |= syscall.S_IFIFO
	case m&fs.ModeSocket != 0:
		mode |= syscall.S_IFSOCK
	case m&fs.ModeCharDevice != 0:
		mode |= syscall.S_IFCHR
	case m&fs.ModeDevice != 0:
		mode |= syscall.S_IFBLK
	default:
		mode |= syscall.S_IFREG
	}
	if m&fs.ModeSetuid != 0 {
		mode |= syscall.S_ISUID
	}
	if m&fs.ModeSetgid != 0 {
		mode |= syscall.S_ISGID
	}
	if m&fs.ModeSticky != 0 {
		mode |= syscall.S_ISVTX
	}
	dev, ino, nlink := fileIdentity(info)
	mtime := float64(info.ModTime().UnixMilli())
	return map[string]any{
		"dev": dev, "ino": ino, "mode": mode, "nlink": nlink, "uid": 0, "gid": 0, "rdev": 0,
		"size": info.Size(), "blksize": 0, "blocks": 0,
		"atimeMs": mtime, "mtimeMs": mtime, "ctimeMs": mtime,
	}
}

var errnoCodes = map[syscall.Errno]string{
	syscall.EPERM: "EPERM", syscall.ENOENT: "ENOENT", syscall.EIO: "EIO", syscall.EBADF: "EBADF",
	syscall.EACCES: "EACCES", syscall.EBUSY: "EBUSY", syscall.EEXIST: "EEXIST", syscall.EXDEV: "EXDEV",
	syscall.ENOTDIR: "ENOTDIR", syscall.EISDIR: "EISDIR", syscall.EINVAL: "EINVAL", syscall.ENOSPC: "ENOSPC",
	syscall.EROFS: "EROFS", syscall.ENAMETOOLONG: "ENAMETOOLONG", syscall.ENOSYS: "ENOSYS",
	syscall.ENOTEMPTY: "ENOTEMPTY", syscall.ELOOP: "ELOOP", syscall.EMLINK: "EMLINK", syscall.EFBIG: "EFBIG",
}

// errCode is the Node.js code of err.
func errCode(err error) string {
	if errno, ok := errors.AsType[syscall.Errno](err); ok {
		if code, ok := errnoCodes[errno]; ok {
			return code
		}
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "ENOENT"
	case errors.Is(err, fs.ErrExist):
		return "EEXIST"
	case errors.Is(err, fs.ErrPermission):
		return "EACCES"
	}
	return "EIO"
}
