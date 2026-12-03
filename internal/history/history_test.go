package history

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type fixture struct {
	t     *testing.T
	store *Store
	path  string
	now   time.Time
}

func newFixture(t *testing.T) *fixture {
	f := &fixture{t: t, path: filepath.Join(t.TempDir(), "design.ble"), now: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)}
	f.store = NewStore(filepath.Join(t.TempDir(), "History"))
	f.store.Now = func() time.Time { return f.now }
	return f
}

func (f *fixture) record(content string, reason Reason) bool {
	f.t.Helper()
	ok, err := f.store.Record(f.path, []byte(content), reason)
	if err != nil {
		f.t.Fatal(err)
	}
	return ok
}

func (f *fixture) list() []Version {
	f.t.Helper()
	vs, err := f.store.List(f.path)
	if err != nil {
		f.t.Fatal(err)
	}
	return vs
}

func (f *fixture) snapshots() []string {
	f.t.Helper()
	dir, _ := f.store.dir(f.path)
	files, _ := filepath.Glob(filepath.Join(dir, snapshotGlob))
	return files
}

func TestRecordSkipsContentEqualToNewestVersion(t *testing.T) {
	f := newFixture(t)
	if !f.record("one", Autosaved) {
		t.Fatal("first version not recorded")
	}
	f.now = f.now.Add(time.Hour)
	if f.record("one", BeforeRestore) {
		t.Fatal("unchanged content recorded")
	}
	f.record("two", BeforeRestore)
	f.now = f.now.Add(time.Hour)
	f.record("one", BeforeRestore) // a revert is a new version
	if got := len(f.list()); got != 3 {
		t.Fatalf("versions = %d, want 3", got)
	}
}

func TestKeptVersionEqualToAutosaveSurvivesCoalescing(t *testing.T) {
	f := newFixture(t)
	f.record("one", Autosaved)
	f.record("one", BeforeAgent)
	f.record("two", Autosaved)
	vs := f.list()
	if len(vs) != 2 || vs[1].Reason != BeforeAgent {
		t.Fatalf("versions = %+v, want the agent's starting point kept", vs)
	}
}

func TestListIsNewestFirstAndReadReturnsContent(t *testing.T) {
	f := newFixture(t)
	f.record("old", BeforeAgent)
	f.now = f.now.Add(time.Minute)
	f.record("new", BeforeAgent)
	vs := f.list()
	if len(vs) != 2 || vs[0].Size != 3 || vs[1].Size != 3 {
		t.Fatalf("versions = %+v", vs)
	}
	for i, want := range []string{"new", "old"} {
		got, err := f.store.Read(f.path, vs[i])
		if err != nil || string(got) != want {
			t.Fatalf("Read(%d) = %q, %v; want %q", i, got, err, want)
		}
	}
}

func TestAutosavesCoalesceWithinWindowOnly(t *testing.T) {
	f := newFixture(t)
	start := f.now
	f.record("a", Autosaved)
	f.now = start.Add(2 * time.Minute)
	f.record("b", Autosaved)
	f.now = start.Add(4 * time.Minute)
	f.record("c", Autosaved)
	vs := f.list()
	if len(vs) != 1 || !vs[0].Time.Equal(f.now) {
		t.Fatalf("versions = %+v, want one at %v", vs, f.now)
	}
	if got, _ := f.store.Read(f.path, vs[0]); string(got) != "c" {
		t.Fatalf("content = %q, want c", got)
	}
	if n := len(f.snapshots()); n != 1 {
		t.Fatalf("snapshots = %d, want replaced snapshots removed", n)
	}

	f.now = start.Add(6 * time.Minute)
	f.record("d", Autosaved)
	if got := len(f.list()); got != 2 {
		t.Fatalf("versions = %d after window passed, want 2", got)
	}
}

func TestExplicitVersionsAreNeverCoalesced(t *testing.T) {
	f := newFixture(t)
	f.record("a", Autosaved)
	f.now = f.now.Add(time.Minute)
	f.record("b", BeforeAgent)
	f.now = f.now.Add(time.Minute)
	f.record("c", Autosaved) // newest is not an autosave, so this appends
	f.now = f.now.Add(time.Minute)
	f.record("d", BeforeRestore)
	if got := len(f.list()); got != 4 {
		t.Fatalf("versions = %d, want 4", got)
	}
}

func TestPruneThinsOldVersionsAndRemovesUnreferencedSnapshots(t *testing.T) {
	f := newFixture(t)
	now := f.now
	record := func(age time.Duration, content string) {
		f.now = now.Add(-age)
		f.record(content, BeforeRestore)
	}
	record(40*24*time.Hour, "ancient")
	record(10*24*time.Hour+time.Minute, "day-old") // same day as the next: only the newer survives
	record(10*24*time.Hour, "day-new")
	record(3*24*time.Hour+10*time.Minute, "hour-old")
	record(3*24*time.Hour+5*time.Minute, "hour-new")
	record(3*24*time.Hour-2*time.Hour, "other-hour")
	record(20*time.Hour, "recent-a")
	record(19*time.Hour, "recent-b")
	f.now = now
	f.record("current", BeforeRestore)

	got := make([]string, 0, len(f.list()))
	for _, v := range f.list() {
		b, err := f.store.Read(f.path, v)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, string(b))
	}
	want := []string{"current", "recent-b", "recent-a", "other-hour", "hour-new", "day-new"}
	if len(got) != len(want) {
		t.Fatalf("kept %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("kept %v, want %v", got, want)
		}
	}
	if n := len(f.snapshots()); n != len(want) {
		t.Fatalf("snapshots = %d, want %d", n, len(want))
	}
}

func TestMoveKeepsHistoryUnderNewPath(t *testing.T) {
	f := newFixture(t)
	f.record("one", BeforeRestore)
	f.now = f.now.Add(time.Hour)
	f.record("two", BeforeRestore)
	newPath := filepath.Join(filepath.Dir(f.path), "renamed.ble")
	if err := f.store.Move(f.path, newPath); err != nil {
		t.Fatal(err)
	}
	if got := f.list(); len(got) != 0 {
		t.Fatalf("old path still has %d versions", len(got))
	}
	vs, err := f.store.List(newPath)
	if err != nil || len(vs) != 2 {
		t.Fatalf("List(new) = %v, %v", vs, err)
	}
	if got, err := f.store.Read(newPath, vs[0]); err != nil || string(got) != "two" {
		t.Fatalf("Read = %q, %v", got, err)
	}
	f.now = f.now.Add(time.Hour)
	if _, err := f.store.Record(newPath, []byte("three"), BeforeRestore); err != nil {
		t.Fatal(err)
	}
	if vs, _ := f.store.List(newPath); len(vs) != 3 {
		t.Fatalf("versions after move = %d, want 3", len(vs))
	}
}

func TestMoveWithoutHistoryIsNoOp(t *testing.T) {
	f := newFixture(t)
	if err := f.store.Move(f.path, f.path+".moved"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f.store.root); err == nil {
		t.Fatal("move created a store directory")
	}
}

func TestSnapshotsAreCompressed(t *testing.T) {
	f := newFixture(t)
	content := string(bytes.Repeat([]byte("pen "), 10000))
	f.record(content, BeforeRestore)
	info, err := os.Stat(f.snapshots()[0])
	if err != nil || info.Size() >= int64(len(content)) {
		t.Fatalf("snapshot size = %v, %v; want compressed", info, err)
	}
}
