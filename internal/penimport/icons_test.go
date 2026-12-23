package penimport

import "testing"

func TestPenDevIcon(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		library, icon string
		weight        float64
		want          string
	}{
		{"phosphor", "house", 0, "ph:house"},
		{"phosphor", "House", 400, "ph:house"},
		{"phosphor", "arrow-left", 100, "ph:arrow-left-thin"},
		{"phosphor", "arrow-left", 300, "ph:arrow-left-light"},
		{"phosphor", "arrow-left", 700, "ph:arrow-left-bold"},
		{"Material Symbols Outlined", "arrow_back", 0, "material-symbols:arrow-back-outline"},
		{"Material Symbols Rounded", "home", 0, "material-symbols:home-outline-rounded"},
		{"Material Symbols Sharp", "favorite-fill", 0, "material-symbols:favorite-sharp"},
		{"Material Symbols Outlined", "favorite-fill", 0, "material-symbols:favorite"},
	} {
		library, icon, ok := penDevIcon(c.library, c.icon, c.weight)
		if got := library + ":" + icon; !ok || got != c.want {
			t.Errorf("penDevIcon(%q, %q, %g) = %q, %v; want %q", c.library, c.icon, c.weight, got, ok, c.want)
		}
	}
	if _, _, ok := penDevIcon("lucide", "house", 0); ok {
		t.Error("lucide is already an Iconify set and should not be mapped")
	}
}
