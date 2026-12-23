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
	return &fileRoots{fixed: []string{
		docpath.Canonical(data),
		docpath.Canonical(cache),
		docpath.Canonical(tmp),
	}}, nil
}

// projectRoots are the canonical folders of the registered projects.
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
	r.projects = r.projects[:0]
	for _, p := range registered {
		r.projects = append(r.projects, docpath.Canonical(p.Path))
	}
	r.loaded = time.Now()
	return r.projects
}

func (r *fileRoots) isProject(root string) bool {
	return slices.Contains(r.projectRoots(), root)
}

// allows reports whether path, with its links resolved, is in one of the
// roots.
func (r *fileRoots) allows(path string) bool {
	resolved := docpath.Canonical(path)
	for _, root := range append(r.fixed, r.projectRoots()...) {
		if within(root, resolved) {
			return true
		}
	}
	return false
}

// leadsTo reports whether path is a folder on the way to one of the roots,
// which may be inspected though not read: Go looks at each folder of a path to
// resolve its links, and at a missing folder's parents to create it.
func (r *fileRoots) leadsTo(path string) bool {
	for _, root := range append(r.fixed, r.projectRoots()...) {
		if within(path, root) {
			return true
		}
	}
	return false
}

func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && filepath.IsLocal(rel)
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

//nolint:wrapcheck // the error's errno goes back to the browser as is
func (s *Server) fsCall(op string, a fsArgs, body io.Reader) (any, []byte, error) {
	path := filepath.Clean(a.Path)
	if !filepath.IsAbs(path) {
		return nil, nil, syscall.EINVAL
	}
	inspect := op == "stat" || op == "lstat" || op == "readlink"
	if !s.files.allows(path) && (!inspect || !s.files.leadsTo(path)) {
		return nil, nil, errOutside
	}
	if a.To != "" && !s.files.allows(filepath.Clean(a.To)) {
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
	switch op {
	case "open":
		return openFile(path, a.Flags, os.FileMode(a.Mode&0o777))
	case "write":
		info, err := writeFile(path, os.FileMode(a.Mode&0o777), body)
		if err != nil {
			return nil, nil, err
		}
		return map[string]any{"stat": statOf(info)}, nil, nil
	case "stat", "lstat":
		stat := os.Stat
		if op == "lstat" {
			stat = os.Lstat
		}
		info, err := stat(path)
		if err != nil {
			return nil, nil, err
		}
		return map[string]any{"stat": statOf(info)}, nil, nil
	case "readdir":
		entries, err := os.ReadDir(path)
		if err != nil {
			return nil, nil, err
		}
		names := make([]string, len(entries))
		for i, e := range entries {
			names[i] = e.Name()
		}
		return map[string]any{"names": names}, nil, nil
	case "readlink":
		target, err := os.Readlink(path)
		return map[string]any{"target": target}, nil, err
	}
	return map[string]any{}, nil, change(op, path, a)
}

// change runs a call that only changes the filesystem.
//
//nolint:wrapcheck // the error's errno goes back to the browser as is
func change(op, path string, a fsArgs) error {
	switch op {
	case "mkdir":
		return os.Mkdir(path, os.FileMode(a.Mode&0o777))
	case "rmdir":
		return syscall.Rmdir(path)
	case "unlink":
		return syscall.Unlink(path)
	case "rename":
		return os.Rename(path, filepath.Clean(a.To))
	case "symlink":
		return os.Symlink(a.Target, path)
	case "link":
		return os.Link(filepath.Clean(a.Target), path)
	case "chmod":
		return os.Chmod(path, os.FileMode(a.Mode&0o7777))
	case "truncate":
		return os.Truncate(path, a.Size)
	case "utimes":
		return os.Chtimes(path, seconds(a.Atime), seconds(a.Mtime))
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
func openFile(path string, flags int, mode os.FileMode) (any, []byte, error) {
	if flags&jsCREAT != 0 && flags&jsEXCL != 0 {
		if m := mygoSibling.FindStringSubmatch(filepath.Base(path)); m != nil {
			if _, err := os.Stat(filepath.Join(filepath.Dir(path), m[1])); err == nil {
				return nil, nil, fs.ErrPermission
			}
		}
	}
	if flags&jsCREAT != 0 {
		create := os.O_CREATE | os.O_WRONLY
		if flags&jsEXCL != 0 {
			create |= os.O_EXCL
		}
		f, err := os.OpenFile(path, create, mode) //nolint:gosec // a path in the roots browsers may write
		if err != nil {
			return nil, nil, err
		}
		if err := f.Close(); err != nil {
			return nil, nil, err
		}
	}
	info, err := os.Stat(path)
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
	data, err := os.ReadFile(path) //nolint:gosec // a path in the roots browsers may read
	if err != nil {
		return nil, nil, err
	}
	return result, data, nil
}

// writeFile replaces the file at path, through its links, with the request's
// body, keeping the file's permissions; a new file gets mode.
//
//nolint:wrapcheck // the error's errno goes back to the browser as is
func writeFile(path string, mode os.FileMode, body io.Reader) (os.FileInfo, error) {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	if mode == 0 {
		mode = 0o644
	}
	data, err := io.ReadAll(body)
	if err != nil {
		return nil, fmt.Errorf("read the contents: %w", err)
	}
	if err := atomicfile.WriteFile(path, data, mode); err != nil {
		return nil, err
	}
	return os.Stat(path)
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
