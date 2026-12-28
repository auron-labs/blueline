package projects

// folders.go: the .blueline folder of a project, which holds designs in
// folders of any depth, and the operations on those folders. A folder is named
// by its slash-separated path inside .blueline; "" is .blueline itself.

import (
	"blueline/internal/ble"
	"blueline/internal/designfile"
	"blueline/internal/docpath"
	"blueline/internal/imagestore"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

const (
	// librariesDirName is the folder in .blueline holding the project's
	// copies of component libraries, one folder each.
	librariesDirName = "libraries"
	// The folder beside a design that stores its fonts; imagestore.Dir
	// stores its images.
	fontsDirName = "fonts"
	// An export for agents is a folder of frame images and this manifest.
	exportManifestName = "manifest.json"
)

// reservedFolder reports whether the folder called name in parent holds files
// Blueline keeps for itself rather than designs.
func reservedFolder(parent, name string) bool {
	name = strings.ToLower(name)
	if strings.HasPrefix(name, ".") || name == imagestore.Dir || name == fontsDirName {
		return true
	}
	// Vendored libraries, and the files script layers read.
	return parent == "" && slices.Contains([]string{librariesDirName, "scripts", "data", "types"}, name)
}

// VendoredDir is the folder of the project at root that holds its copies of
// component libraries.
func VendoredDir(root string) string { return filepath.Join(DesignDir(root), librariesDirName) }

// ParentFolder is the folder holding the entry at rel.
func ParentFolder(rel string) string {
	if dir := path.Dir(rel); dir != "." {
		return dir
	}
	return ""
}

// walkDesignFolder visits every folder and file in the .blueline folder of the
// project at root, at any depth, leaving out hidden entries and reserved
// folders. rel is slash-separated and relative to .blueline. A project that
// has no .blueline folder yet has nothing to visit.
func walkDesignFolder(root string, visit func(rel string, entry fs.DirEntry)) error {
	// .blueline itself may be a symlink, which WalkDir would not follow.
	dir, err := filepath.EvalSymlinks(DesignDir(root))
	if errors.Is(err, fs.ErrNotExist) {
		if _, statErr := os.Stat(root); statErr == nil {
			return nil
		}
	}
	if err != nil {
		return fmt.Errorf("design folder: %w", err)
	}
	err = filepath.WalkDir(dir, func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			if file != dir && errors.Is(err, fs.ErrNotExist) {
				return nil // removed while being listed
			}
			if file != dir && errors.Is(err, fs.ErrPermission) {
				slog.Debug("design folder not readable", "path", file, "error", err)
				return nil // one closed folder must not hide the rest
			}
			return err
		}
		if file == dir {
			if !entry.IsDir() {
				return fmt.Errorf("%s is not a folder", dir)
			}
			return nil
		}
		rel, err := filepath.Rel(dir, file)
		if err != nil {
			return fmt.Errorf("locate %s: %w", file, err)
		}
		rel = filepath.ToSlash(rel)
		switch {
		case entry.IsDir() && reservedFolder(ParentFolder(rel), entry.Name()):
			return fs.SkipDir
		case !entry.IsDir() && strings.HasPrefix(entry.Name(), "."):
			return nil
		}
		visit(rel, entry)
		return nil
	})
	if err != nil {
		return fmt.Errorf("read design folder: %w", err)
	}
	return nil
}

func isDesignEntry(entry fs.DirEntry) bool {
	return !entry.IsDir() && docpath.IsDocument(entry.Name())
}

// DesignFiles lists the .ble files of the project at root, at any depth.
// Vendored libraries are not among them.
func DesignFiles(root string) ([]string, error) {
	var files []string
	err := walkDesignFolder(root, func(rel string, entry fs.DirEntry) {
		if isDesignEntry(entry) {
			files = append(files, filepath.Join(DesignDir(root), filepath.FromSlash(rel)))
		}
	})
	return files, err
}

// DiscoverFolders lists the project's design folders, at any depth and with or
// without designs, in path order. Export output is not listed.
func DiscoverFolders(p Project) ([]string, error) {
	var folders []string
	exports, designed := map[string]bool{}, map[string]bool{}
	err := walkDesignFolder(p.Path, func(rel string, entry fs.DirEntry) {
		switch {
		case entry.IsDir():
			folders = append(folders, rel)
		case entry.Name() == exportManifestName:
			exports[ParentFolder(rel)] = true
		case isDesignEntry(entry):
			for folder := ParentFolder(rel); folder != ""; folder = ParentFolder(folder) {
				designed[folder] = true
			}
		}
	})
	if err != nil {
		return nil, fmt.Errorf("list folders: %w", err)
	}
	folders = slices.DeleteFunc(folders, func(f string) bool { return exports[f] && !designed[f] })
	slices.Sort(folders)
	return folders, nil
}

func checkFolderName(parent, name string) error {
	if !docpath.IsName(name) {
		return fmt.Errorf("%q is not a valid folder name", name)
	}
	if reservedFolder(parent, name) {
		return fmt.Errorf("Blueline keeps the folder name %q for its own files", name) //nolint:staticcheck // the product name
	}
	return nil
}

// folderDir resolves folder to the project's location and the directory it
// names, which must be a design folder reached without a symlink below
// .blueline. Asking for .blueline itself creates it.
func folderDir(p Project, folder string) (root, dir string, err error) {
	if root, err = p.Root(); err != nil {
		return "", "", err
	}
	design := DesignDir(root)
	if folder == "" {
		if err := os.MkdirAll(design, 0o755); err != nil { //nolint:gosec // G301: a design folder in the person's project gets ordinary permissions
			return "", "", fmt.Errorf("create design folder: %w", err)
		}
		return root, design, nil
	}
	parent := ""
	for name := range strings.SplitSeq(folder, "/") {
		if err := checkFolderName(parent, name); err != nil {
			return "", "", err
		}
		parent = path.Join(parent, name)
	}
	dir = filepath.Join(design, filepath.FromSlash(folder))
	realDesign, err := filepath.EvalSymlinks(design)
	if err != nil {
		return "", "", fmt.Errorf("design folder: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", "", fmt.Errorf("folder %s: %w", folder, err)
	}
	if resolved != filepath.Join(realDesign, filepath.FromSlash(folder)) {
		return "", "", fmt.Errorf("folder %s is a link to somewhere else", folder)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", "", fmt.Errorf("folder %s: %w", folder, err)
	}
	if !info.IsDir() {
		return "", "", fmt.Errorf("%s is not a folder", folder)
	}
	return root, dir, nil
}

// CreateDesignIn writes an empty design called name in folder, adding a number
// when that name is taken.
func CreateDesignIn(p Project, folder, name string) (string, error) {
	var data strings.Builder
	if err := ble.NewDocument().Write(&data); err != nil {
		return "", err
	}
	return createIn(p, folder, name, []byte(data.String()))
}

// createIn writes data as a new document in folder of the project's design
// folder, adding a number to name when the name is taken.
func createIn(p Project, folder, name string, data []byte) (string, error) {
	_, dir, err := folderDir(p, folder)
	if err != nil {
		return "", err
	}
	return writeNewDesign(dir, name, data)
}

// CreateFolder makes the folder name inside parent and returns its path.
func CreateFolder(p Project, parent, name string) (string, error) {
	_, dir, err := folderDir(p, parent)
	if err != nil {
		return "", err
	}
	name = strings.TrimSpace(name)
	if err := checkFolderName(parent, name); err != nil {
		return "", err
	}
	err = os.Mkdir(filepath.Join(dir, name), 0o755) //nolint:gosec // G301: a design folder in the person's project gets ordinary permissions
	if errors.Is(err, fs.ErrExist) {
		return "", fmt.Errorf("%s already exists", name)
	}
	if err != nil {
		return "", fmt.Errorf("create folder: %w", err)
	}
	return path.Join(parent, name), nil
}

// FolderDesigns lists the design files in folder and the folders below it.
func FolderDesigns(p Project, folder string) ([]string, error) {
	root, dir, err := folderDir(p, folder)
	if err != nil {
		return nil, err
	}
	files, err := DesignFiles(root)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(files, func(file string) bool { return !strings.HasPrefix(file, dir+string(filepath.Separator)) }), nil
}

// FolderDependents lists the designs and libraries outside folder that import
// a design system, or use an image, font or script, inside it, and so would
// break were it deleted. They are slash-separated paths inside .blueline. A
// design that does not load is not listed.
func FolderDependents(p Project, folder string) ([]string, error) {
	root, dir, err := folderDir(p, folder)
	if err != nil {
		return nil, err
	}
	files, err := projectDocuments(root)
	if err != nil {
		return nil, err
	}
	inside := func(file string) bool { return strings.HasPrefix(file, dir+string(filepath.Separator)) }
	var dependents []string
	for _, file := range files {
		if inside(file) {
			continue
		}
		doc, err := designfile.Load(file)
		if err != nil {
			slog.Warn("references not checked in a design that does not load", "path", file, "error", err)
			continue
		}
		uses := false
		retarget(doc, filepath.Dir(file), filepath.Dir(file), func(target string) (string, bool) {
			uses = uses || inside(target)
			return target, false
		})
		if !uses {
			continue
		}
		rel, err := filepath.Rel(DesignDir(root), file)
		if err != nil {
			return nil, fmt.Errorf("locate %s: %w", file, err)
		}
		dependents = append(dependents, filepath.ToSlash(rel))
	}
	return dependents, nil
}

// DeleteFolder removes folder and everything in it. The caller has the
// person's confirmation.
func DeleteFolder(p Project, folder string) error {
	if folder == "" {
		return errors.New("choose a folder to delete")
	}
	_, dir, err := folderDir(p, folder)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("delete folder: %w", err)
	}
	return nil
}

// FileMove is a design file that moved with its folder.
type FileMove struct{ From, To string }

// RenameFolder gives folder the name name, where it is. The references that
// the project's designs and libraries make to and from its files are rewritten
// to match, and the remembered design follows. It returns the folder's new
// path and the design files that moved; the path is "" only when nothing was
// renamed, so an error with a path reports a step after the rename.
//
// Designs open in an editor, and implementation links, are the caller's to
// move.
func RenameFolder(p Project, folder, name string) (string, []FileMove, error) {
	if folder == "" {
		return "", nil, errors.New("choose a folder to rename")
	}
	root, dir, err := folderDir(p, folder)
	if err != nil {
		return "", nil, err
	}
	name = strings.TrimSpace(name)
	if err := checkFolderName(ParentFolder(folder), name); err != nil {
		return "", nil, err
	}
	renamed := path.Join(ParentFolder(folder), name)
	if renamed == folder {
		return folder, nil, nil
	}
	target := filepath.Join(filepath.Dir(dir), name)
	if taken, err := os.Lstat(target); err == nil {
		// On a filesystem that ignores case, a change of case finds itself.
		if current, err := os.Lstat(dir); err != nil || !os.SameFile(current, taken) {
			return "", nil, fmt.Errorf("%s already exists", name)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", nil, fmt.Errorf("rename folder: %w", err)
	}
	moved := func(file string) (string, bool) {
		if file == dir {
			return target, true
		}
		if rest, ok := strings.CutPrefix(file, dir+string(filepath.Separator)); ok {
			return filepath.Join(target, rest), true
		}
		return file, false
	}
	files, err := projectDocuments(root)
	if err != nil {
		return "", nil, err
	}
	var moves []FileMove
	rewritten := map[string][]byte{}
	for _, file := range files {
		to, inside := moved(file)
		if inside {
			moves = append(moves, FileMove{From: file, To: to})
		}
		data, err := retargetedFile(file, filepath.Dir(file), filepath.Dir(to), moved)
		if err != nil {
			return "", nil, err
		}
		if data != nil {
			rewritten[to] = data
		}
	}
	if err := os.Rename(dir, target); err != nil {
		return "", nil, fmt.Errorf("rename folder: %w", err)
	}
	var errs []error
	for file, data := range rewritten {
		errs = append(errs, rewriteFile(file, data))
	}
	errs = append(errs, renameRememberedFolder(root, folder, renamed))
	return renamed, moves, errors.Join(errs...)
}

func renameRememberedFolder(root, from, to string) error {
	ps, err := Load()
	if err != nil {
		return err
	}
	for i, p := range ps {
		rest, ok := strings.CutPrefix(p.LastDesign, from+"/")
		if ok && docpath.Canonical(p.Path) == root {
			ps[i].LastDesign = to + "/" + rest
			return Save(ps)
		}
	}
	return nil
}
