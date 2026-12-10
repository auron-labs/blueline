package toolhost

import (
	"encoding/json"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
)

// dealRun deals n times, each deal seeing the log the tool would keep.
func dealRun(r *rand.Rand, n int) []directionDeal {
	var log []directionRecord
	deals := make([]directionDeal, n)
	for i := range deals {
		deals[i] = dealDirection(r, log)
		log = append([]directionRecord{{deals[i].Ground, deals[i].HueHint}}, log...)
		log = log[:min(len(log), directionLogSize)]
	}
	return deals
}

func TestDealDirectionBalancesHuesAndAvoidsRecentDeals(t *testing.T) {
	const n = 12000
	deals := dealRun(rand.New(rand.NewPCG(1, 2)), n) //nolint:gosec // G404: a fixed seed for a repeatable test
	buckets := make([]int, 12)
	grounds := map[string]int{}
	for i, d := range deals {
		buckets[d.HueHint/30]++
		grounds[d.Ground]++
		for _, prev := range deals[max(0, i-directionAvoid):i] {
			if hueDistance(prev.HueHint, d.HueHint) < hueSpacing {
				t.Fatalf("deal %d: hue %d within %d degrees of recent %d", i, d.HueHint, hueSpacing, prev.HueHint)
			}
		}
		if i >= 2 && deals[i-1].Ground == d.Ground && deals[i-2].Ground == d.Ground {
			t.Fatalf("deal %d: ground %s three times running", i, d.Ground)
		}
		if d.BuildRank < 3 || d.BuildRank > 7 || len(d.TypeClasses) != classesDealt || len(d.Faces) != classesDealt || d.LayoutPremise == "" {
			t.Fatalf("deal %d is incomplete: %+v", i, d)
		}
	}
	for b, count := range buckets {
		if want := n / 12; count < want*85/100 || count > want*115/100 {
			t.Errorf("hue bucket %d-%d dealt %d times, want about %d", b*30, b*30+30, count, want)
		}
	}
	// The no-repeat rule pulls light below its weight but must leave it the
	// most common ground and every band in use.
	for _, g := range directionGrounds {
		if grounds[g.name] == 0 || g.name != "light" && grounds[g.name] >= grounds["light"] {
			t.Fatalf("grounds dealt: %v", grounds)
		}
	}
}

func TestDealDirectionToolKeepsTwelveDeals(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	var last directionDeal
	for range directionLogSize + 3 {
		result, err := (&toolCall{}).dealDirectionTool()
		if err != nil {
			t.Fatal(err)
		}
		last = result.(directionDeal)
	}
	if len(last.Recent) != directionLogSize {
		t.Fatalf("the deal saw %d recent deals, want %d", len(last.Recent), directionLogSize)
	}
	path, err := directionLogPath()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var log []directionRecord
	if err := json.Unmarshal(raw, &log); err != nil {
		t.Fatal(err)
	}
	if len(log) != directionLogSize || log[0] != (directionRecord{last.Ground, last.HueHint}) {
		t.Fatalf("log = %v, want the last %d deals, newest first", log, directionLogSize)
	}
}

// The faces dealt are the ones direction.md offers instead of its reflex list.
func TestDealtFacesAreNotOnTheReflexList(t *testing.T) {
	skill, err := skillFiles.ReadFile("skills/direction.md")
	if err != nil {
		t.Fatal(err)
	}
	var reflex string
	for _, line := range strings.Split(string(skill), "\n") {
		if strings.Contains(line, "These mean you stopped looking") {
			reflex = line
		}
	}
	if reflex == "" {
		t.Fatal("direction.md has no reflex list")
	}
	for _, class := range typeClasses {
		for _, face := range class.faces {
			if strings.Contains(reflex, " "+face+",") || strings.Contains(reflex, " "+face+";") || strings.Contains(reflex, " "+face+" ") {
				t.Errorf("%s (%s) is on direction.md's reflex list", face, class.name)
			}
		}
	}
}
