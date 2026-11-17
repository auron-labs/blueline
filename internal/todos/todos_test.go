package todos

import (
	"os"
	"strings"
	"testing"
)

func TestTasksSurviveAddUpdateAndRemove(t *testing.T) {
	root := t.TempDir()
	if f, err := Load(root); err != nil || len(f.Tasks) != 0 {
		t.Fatalf("empty project: %+v, %v", f, err)
	}
	first, err := Add(root, "  Replace hero image ", "Home · Hero")
	if err != nil {
		t.Fatal(err)
	}
	second, err := Add(root, "Add dark mode", "")
	if err != nil {
		t.Fatal(err)
	}
	if first.Title != "Replace hero image" || first.ID == second.ID {
		t.Fatalf("added %+v and %+v", first, second)
	}

	done := true
	if _, err := Update(root, first.ID, Change{Done: &done}); err != nil {
		t.Fatal(err)
	}
	if _, err := Remove(root, second.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := Add(root, "Third", ""); err != nil {
		t.Fatal(err)
	}

	f, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if open, closed := f.Counts(); open != 1 || closed != 1 || f.Tasks[0].Location != "Home · Hero" || !f.Tasks[0].Done {
		t.Fatalf("saved list = %+v", f)
	}
}

func TestChangesRefuseWhatCannotBeKept(t *testing.T) {
	root := t.TempDir()
	if _, err := Add(root, "   ", ""); err == nil {
		t.Error("a task without a title was added")
	}
	task, err := Add(root, "Keep", "")
	if err != nil {
		t.Fatal(err)
	}
	empty := " "
	if _, err := Update(root, task.ID, Change{Title: &empty}); err == nil {
		t.Error("a task's title was emptied")
	}
	if _, err := Update(root, "t99", Change{}); err == nil || !strings.Contains(err.Error(), "t99") {
		t.Errorf("update of a missing task: %v", err)
	}
	if _, err := Remove(root, "t99"); err == nil {
		t.Error("removed a task that does not exist")
	}
}

func TestLoadRejectsAnUnknownVersion(t *testing.T) {
	root := t.TempDir()
	if _, err := Add(root, "x", ""); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(root), []byte(`{"version":9,"tasks":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root); err == nil {
		t.Fatal("loaded a file from a newer version")
	}
}
