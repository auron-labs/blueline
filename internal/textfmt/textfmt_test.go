package textfmt

import (
	"testing"
	"time"

	"github.com/dustin/go-humanize"
)

func TestCapitaliseKeepsWholeLetters(t *testing.T) {
	for in, want := range map[string]string{"": "", "édition": "Édition", "frame": "Frame", "1st": "1st"} {
		if got := Capitalise(in); got != want {
			t.Errorf("Capitalise(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPercentRoundsHalvesToEven(t *testing.T) {
	for in, want := range map[float64]string{0.125: "12%", 0.135: "14%", 0.5: "50%", 1: "100%"} {
		if got := Percent(in); got != want {
			t.Errorf("Percent(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestCountSetsThousandsApart(t *testing.T) {
	for n, want := range map[int]string{1: "1 layer", 0: "0 layers", 11428: "11,428 layers", -1204: "-1,204 layers"} {
		if got := Count(n, "layer", "layers"); got != want {
			t.Errorf("Count(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestElideLeavesItsInputAlone(t *testing.T) {
	items := []string{"a", "b", "c", "d"}
	if got := Elide(items, 2, "and %d more"); len(got) != 3 || got[2] != "and 2 more" {
		t.Fatalf("Elide = %q", got)
	}
	if items[2] != "c" {
		t.Fatalf("Elide wrote into its input: %q", items)
	}
}

func TestAgo(t *testing.T) {
	units := []humanize.RelTimeMagnitude{{D: time.Minute, Format: "now"}, {D: time.Hour, Format: "%dm", DivBy: time.Minute}}
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	for at, want := range map[time.Time]string{now.Add(time.Hour): "now", now.Add(-59 * time.Second): "now", now.Add(-59 * time.Minute): "59m"} {
		if got, ok := Ago(at, now, units); !ok || got != want {
			t.Errorf("Ago(%v) = %q, %v, want %q", at, got, ok, want)
		}
	}
	if _, ok := Ago(now.Add(-time.Hour), now, units); ok {
		t.Error("an hour ago is past the table")
	}
}
