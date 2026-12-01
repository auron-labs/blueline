package icons

import (
	"slices"
	"strings"
	"testing"
)

func TestEveryAliasPointsAtAnIcon(t *testing.T) {
	for alias, target := range lucideAliases {
		if _, ok := lucideAccessors[target]; !ok {
			t.Errorf("alias %q points at missing icon %q", alias, target)
		}
		if _, ok := lucideAccessors[alias]; ok {
			t.Errorf("alias %q shadows a real icon", alias)
		}
	}
}

func searchLucide(query string, limit int) []string {
	return Search(&Libraries[0], query, limit)
}

func TestSearchIconsRanksAndCaps(t *testing.T) {
	if got := searchLucide("", 10); got != nil {
		t.Errorf("empty query = %v", got)
	}
	results := searchLucide("arrow-right", 5)
	if len(results) != 5 || results[0] != "arrow-right" {
		t.Errorf("arrow-right = %v", results)
	}
	if all := searchLucide("arrow", 1000); len(all) < 30 || !strings.HasPrefix(all[0], "arrow") {
		t.Errorf("arrow gave %d results starting %v", len(all), all[:3])
	}
	if got := searchLucide("camera", 10); !slices.Contains(got, "camera") || got[0] != "camera" {
		t.Errorf("camera = %v", got)
	}
	// Words match in any order and a renamed icon is found by its old name.
	if got := searchLucide("right arrow", 200); !slices.Contains(got, "arrow-right") {
		t.Errorf("word order: %v", got)
	}
	if got := searchLucide("home", 3); got[0] != "house" {
		t.Errorf("home = %v", got)
	}
	if got := searchLucide("zzzzzz", 10); len(got) != 0 {
		t.Errorf("zzzzzz = %v", got)
	}
}

func TestSearchIconsInEachLibrary(t *testing.T) {
	for _, lib := range Libraries[1:] {
		if lib.iconify {
			continue
		}
		got := Search(&lib, "arrow", 10)
		if len(got) == 0 {
			t.Errorf("%s: no results for arrow", lib.Label)
			continue
		}
		if ref, problem := Resolve(lib.Value, got[0], 0); problem != "" || ref.name != got[0] {
			t.Errorf("%s: result %q does not resolve: %s", lib.Label, got[0], problem)
		}
	}
	if got := Search(&Libraries[1], "arrow back", 10); !slices.Contains(got, "arrow_back") {
		t.Errorf("material results %v lack arrow_back", got)
	}
}

func TestIconifyHasNoBundledSearch(t *testing.T) {
	lib, ok := FindLibrary("iconify")
	if !ok || !lib.iconify {
		t.Fatal("iconify library not registered")
	}
	if got := Search(lib, "home", 10); len(got) != 0 {
		t.Errorf("iconify search = %v, want no bundled results", got)
	}
}
