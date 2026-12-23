package libraries

// vendored_update.go: comparing a project's vendored component libraries with
// the global store, previewing what an update would change and applying it.

import (
	"blueline/internal/atomicfile"
	"blueline/internal/ble"
	"blueline/internal/designfile"
	"blueline/internal/docpath"
	"blueline/internal/projects"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Status is how a vendored library compares with its global source.
// UpdateAvailable and LocallyModified can both be set.
type Status struct {
	Slug            string
	Source          *ble.LibrarySource
	GlobalRevision  int
	UpdateAvailable bool
	LocallyModified bool
	// SourceMissing: the global library is gone or unreadable, or the copy
	// records no source. SourceErr says why.
	SourceMissing bool
	SourceErr     error
}

// UpToDate reports that the copy matches its source and nothing is wrong.
func (s Status) UpToDate() bool {
	return !s.UpdateAvailable && !s.LocallyModified && !s.SourceMissing
}

// Check compares the vendored library with its global source.
func Check(lib Vendored, store Store) (Status, error) {
	status := Status{Slug: lib.Slug}
	if lib.Err != nil {
		return status, lib.Err
	}
	doc, err := designfile.Load(lib.Path)
	if err != nil {
		return status, err
	}
	return status, status.fill(doc, store)
}

func (s *Status) fill(doc *ble.Document, store Store) error {
	meta := doc.ComponentLibrary()
	if meta == nil || meta.Source == nil {
		s.SourceMissing, s.SourceErr = true, errors.New("this copy does not record where it came from")
		return nil
	}
	s.Source = meta.Source
	hash, err := doc.ComponentLibraryHash()
	if err != nil {
		return err
	}
	s.LocallyModified = hash != meta.Source.ContentHash
	global, _, err := store.Read(meta.Source.ID)
	if err != nil {
		s.SourceMissing, s.SourceErr = true, err
		return nil //nolint:nilerr // a source that cannot be read is a status, kept in SourceErr
	}
	s.GlobalRevision = global.Revision
	src := meta.Source
	s.UpdateAvailable = global.Revision > src.Revision || global.Revision == src.Revision && global.ContentHash != src.ContentHash
	return nil
}

// CountUpdates counts the project's vendored libraries that have an
// update available.
func CountUpdates(p projects.Project, store Store) int {
	vendored, err := DiscoverVendored(p)
	if err != nil {
		slog.Warn("library updates not counted", "project", p.Path, "error", err)
		return 0
	}
	n := 0
	for _, lib := range vendored {
		if status, err := Check(lib, store); err == nil && status.UpdateAvailable {
			n++
		}
	}
	return n
}

// DesignBreakage lists the instances of one design that an update would break.
type DesignBreakage struct {
	Design string
	Path   string
	Usages []ble.BreakingUsage
}

// UpdatePlan previews an update: what changes in the library, which
// mockup instances break and which bindings are dropped.
type UpdatePlan struct {
	Library       Vendored
	Status        Status
	FromRevision  int
	ToRevision    int
	Diff          ble.LibraryDiff
	Breaking      []DesignBreakage
	BindingLosses []ble.BindingLoss
}

// PlanUpdate reads the vendored library and its global source and
// describes what updating would change. It writes nothing.
func PlanUpdate(p projects.Project, store Store, slug string) (UpdatePlan, error) {
	root, err := p.Root()
	if err != nil {
		return UpdatePlan{}, err
	}
	lib, err := vendoredBySlug(root, slug)
	if err != nil {
		return UpdatePlan{}, err
	}
	vendored, err := designfile.Load(lib.Path)
	if err != nil {
		return UpdatePlan{}, err
	}
	plan := UpdatePlan{Library: lib, FromRevision: vendored.ComponentLibrary().Revision}
	plan.Status.Slug = slug
	if err := plan.Status.fill(vendored, store); err != nil {
		return plan, err
	}
	if plan.Status.SourceMissing {
		return plan, fmt.Errorf("%s has no global source: %w", lib.Name, plan.Status.SourceErr)
	}
	global, next, err := store.Read(plan.Status.Source.ID)
	if err != nil {
		return plan, err
	}
	plan.ToRevision = global.Revision
	plan.Diff = ble.DiffComponentLibraries(vendored, next)
	if plan.BindingLosses, err = ble.BindingLosses(vendored, next); err != nil {
		return plan, err
	}
	plan.Breaking, err = breakingDesigns(root, lib.Path, next)
	return plan, err
}

func vendoredBySlug(root, slug string) (Vendored, error) {
	if slug == "" || slug != filepath.Base(slug) || strings.HasPrefix(slug, ".") {
		return Vendored{}, fmt.Errorf("invalid library folder %q", slug)
	}
	lib := readVendored(filepath.Join(projects.VendoredDir(root), slug))
	return lib, lib.Err
}

// breakingDesigns finds, in every design of the project that imports the
// vendored library at path, the instances next would break.
func breakingDesigns(root, path string, next *ble.Document) ([]DesignBreakage, error) {
	files, err := projects.DesignFiles(root)
	if err != nil {
		return nil, fmt.Errorf("list designs: %w", err)
	}
	var out []DesignBreakage
	for _, file := range files {
		doc, err := designfile.Load(file)
		if err != nil {
			continue
		}
		var usages []ble.BreakingUsage
		for _, alias := range doc.ImportAliases(path) {
			usages = append(usages, doc.BreakingUsages(alias, next)...)
		}
		if len(usages) > 0 {
			out = append(out, DesignBreakage{Design: docpath.Title(projects.ShortPath(file)), Path: file, Usages: usages})
		}
	}
	return out, nil
}

// LocallyModifiedError reports an update refused because it would overwrite
// edits made to the project's copy.
type LocallyModifiedError struct{ Library string }

func (e *LocallyModifiedError) Error() string {
	return e.Library + " was modified in this project; confirm to overwrite those changes"
}

// UpdateResult reports an applied update.
type UpdateResult struct {
	Library      Vendored
	FromRevision int
	ToRevision   int
	// Dropped are the bindings that could not be carried over.
	Dropped []ble.BindingLoss
}

// ApplyUpdate replaces the vendored library with the current global
// revision, keeping its folder and file name so designs that import it stay
// valid, replays its token bindings against the new revision and re-records
// where it came from. A copy modified in the project is replaced only when
// overwriteLocal is set.
func ApplyUpdate(p projects.Project, store Store, slug string, overwriteLocal bool) (UpdateResult, error) {
	root, err := p.Root()
	if err != nil {
		return UpdateResult{}, err
	}
	lib, err := vendoredBySlug(root, slug)
	if err != nil {
		return UpdateResult{}, err
	}
	vendored, err := designfile.Load(lib.Path)
	if err != nil {
		return UpdateResult{}, err
	}
	var status Status
	if err := status.fill(vendored, store); err != nil {
		return UpdateResult{}, err
	}
	switch {
	case status.SourceMissing:
		return UpdateResult{}, fmt.Errorf("%s has no global source: %w", lib.Name, status.SourceErr)
	case status.LocallyModified && !overwriteLocal:
		return UpdateResult{}, &LocallyModifiedError{Library: lib.Name}
	case !status.UpdateAvailable && !status.LocallyModified:
		return UpdateResult{}, fmt.Errorf("%s is already up to date", lib.Name)
	}
	global, next, err := store.Read(status.Source.ID)
	if err != nil {
		return UpdateResult{}, err
	}
	libsDir := projects.VendoredDir(root)
	stage, err := os.MkdirTemp(libsDir, ".vendor-")
	if err != nil {
		return UpdateResult{}, fmt.Errorf("stage library update: %w", err)
	}
	defer func() { _ = os.RemoveAll(stage) }() // gone already on success
	dropped, err := stageUpdate(stage, global, next, vendored, filepath.Base(lib.Path))
	if err != nil {
		return UpdateResult{}, err
	}
	if err := swapDir(libsDir, lib.Dir, stage); err != nil {
		return UpdateResult{}, err
	}
	return UpdateResult{Library: readVendored(lib.Dir), FromRevision: vendored.ComponentLibrary().Revision, ToRevision: global.Revision, Dropped: dropped}, nil
}

// stageUpdate builds the updated library folder in stage: the global folder's
// files, and the document under fileName with the bindings replayed and the
// source recorded.
func stageUpdate(stage string, global Library, next, vendored *ble.Document, fileName string) ([]ble.BindingLoss, error) {
	if err := copyTree(global.Dir, stage); err != nil {
		return nil, err
	}
	if err := os.Remove(filepath.Join(stage, filepath.Base(global.Path))); err != nil {
		return nil, fmt.Errorf("replace library file: %w", err)
	}
	meta := next.ComponentLibrary()
	meta.Source = &ble.LibrarySource{ID: meta.ID, Revision: meta.Revision, ContentHash: meta.ContentHash, VendoredAt: time.Now().UTC().Truncate(time.Second)}
	meta.Bindings, meta.BindingImport = nil, nil
	next.SetDir(stage)
	dropped, err := next.ReplayBindings(vendored)
	if err != nil {
		return nil, err
	}
	hash, err := next.ComponentLibraryHash()
	if err != nil {
		return nil, err
	}
	if hash != meta.Source.ContentHash {
		return nil, fmt.Errorf("the global library %q does not match its recorded hash; open and save it in the library editor first", meta.Name)
	}
	data, err := next.Bytes()
	if err != nil {
		return nil, err
	}
	return dropped, atomicfile.WriteFile(filepath.Join(stage, fileName), data, 0o600)
}

// swapDir puts the staged folder in place of dest, restoring dest if that fails.
func swapDir(parent, dest, stage string) error {
	backup, err := os.MkdirTemp(parent, ".vendor-old-")
	if err != nil {
		return fmt.Errorf("stage rollback folder: %w", err)
	}
	defer func() { _ = os.RemoveAll(backup) }()
	held := filepath.Join(backup, "previous")
	if err := os.Rename(dest, held); err != nil {
		return fmt.Errorf("move old library aside: %w", err)
	}
	if err := os.Rename(stage, dest); err != nil {
		if restore := os.Rename(held, dest); restore != nil {
			return fmt.Errorf("%w (and restoring the old copy failed: %w)", err, restore)
		}
		return fmt.Errorf("install updated library: %w", err)
	}
	return nil
}
