package penimport

import (
	"blueline/internal/ble"
	"testing"
)

// The document's version, not its file name, says it is pen.dev's, whose
// repeated ids are tolerated; a native document keeps them for Parse to reject.
func TestToNativeRenamesRepeatedIDsOnlyInPenDevDocuments(t *testing.T) {
	for version, want := range map[string]string{ble.PenDevVersion: "a-2", ble.FormatVersion: "a"} {
		doc := map[string]any{"version": version, "children": []any{
			map[string]any{"id": "a", "type": "frame"},
			map[string]any{"id": "a", "type": "frame"},
		}}
		if err := ToNative(doc); err != nil {
			t.Fatal(err)
		}
		if got := doc["children"].([]any)[1].(map[string]any)["id"]; got != want {
			t.Errorf("version %s: second id = %v, want %s", version, got, want)
		}
	}
}
