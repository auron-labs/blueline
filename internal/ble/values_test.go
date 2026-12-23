package ble

import "testing"

func TestLibraryDiffComparesNumbersByValue(t *testing.T) {
	vendored := parseDuplicateDoc(t, `{"version":"1","blueline":{"schemaVersion":1,"componentLibrary":{"id":"kit","name":"Kit","revision":1}},"children":[{"id":"button","type":"frame","reusable":true,"width":120,"height":40.0}]}`)
	next := parseDuplicateDoc(t, `{"version":"1","blueline":{"schemaVersion":1,"componentLibrary":{"id":"kit","name":"Kit","revision":2}},"children":[{"id":"button","type":"frame","reusable":true,"width":120.0,"height":40}]}`)
	if diff := DiffComponentLibraries(vendored, next); len(diff.ComponentsChanged) != 0 {
		t.Fatalf("rewriting 120 as 120.0 changed %v", diff.ComponentsChanged)
	}
	next.Find("button").Set("width", 121.0)
	if diff := DiffComponentLibraries(vendored, next); len(diff.ComponentsChanged) != 1 {
		t.Fatalf("a new width is a change, got %+v", diff)
	}
}
