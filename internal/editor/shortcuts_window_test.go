package editor

import "testing"

func TestShortcutRowsSplitEveryCategory(t *testing.T) {
	rows := shortcutRows(loadPrefs("").shortcutReference())
	if len(rows) < 2 || rows[0].category != "Tools" || rows[len(rows)-1].category != "Undo" {
		t.Fatalf("rows=%v", rows)
	}
	for _, row := range rows {
		if row.category == "" || row.keys == "" {
			t.Fatalf("incomplete row %+v", row)
		}
	}
}
