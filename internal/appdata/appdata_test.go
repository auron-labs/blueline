package appdata

import "testing"

// Version history and saved conversations live in folders named by PathKey,
// so a different key would hide every user's existing ones.
func TestPathKeyKeepsTheNamesOfExistingFolders(t *testing.T) {
	if got, want := PathKey("/Users/ada/Projects/App"), "4f8648709d3afebd911dedb875a041c5"; got != want {
		t.Fatalf("PathKey = %s, want %s", got, want)
	}
}
