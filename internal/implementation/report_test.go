package implementation

import (
	"blueline/internal/ble"
	"errors"
	"slices"
	"testing"
)

func TestReportCountsLinksAndLeavesOutAnnotations(t *testing.T) {
	p := newProject(t, true)
	p.write(t, ".blueline/More.ble", `{"version":"1","children":[
		{"id":"settings","type":"frame","name":"Settings","width":100,"height":100},
		{"id":"caption","type":"text","content":"A note"}]}`)
	// Artwork is not a screen waiting to be built.
	p.write(t, ".blueline/Logo.art.ble", `{"version":"1","blueline":{"schemaVersion":1,"art":{}},"children":[
		{"id":"mark","type":"frame","width":64,"height":64}]}`)
	p.mark(t, "button", "src/Button.tsx")
	p.mark(t, "home", "src/Button.tsx")
	p.write(t, "src/Button.tsx", "changed\n")

	report, err := Report(p.root, p.root, "", func(design string) (*ble.Document, error) { return LoadDesign(p.root, design) })
	if err != nil {
		t.Fatal(err)
	}
	if want := (Totals{Unverified: 2, Unlinked: 1}); report.Totals != want {
		t.Fatalf("totals = %+v, want %+v", report.Totals, want)
	}
	if got := report.Totals.NotInSync(); got != 2 {
		t.Errorf("not in sync = %d, want 2", got)
	}
	var unlinked []NodeRef
	for _, d := range report.Designs {
		unlinked = append(unlinked, d.Unlinked...)
	}
	if len(unlinked) != 1 || unlinked[0].ID != "settings" {
		t.Errorf("unlinked = %+v, want only the Settings screen", unlinked)
	}
}

func TestReportRefusesAProjectThatDoesNotTrack(t *testing.T) {
	p := newProject(t, false)
	if _, err := Report(p.root, p.root, "", func(design string) (*ble.Document, error) { return LoadDesign(p.root, design) }); !errors.Is(err, ErrNotEnabled) {
		t.Fatalf("err = %v, want ErrNotEnabled", err)
	}
}

func TestReportKeepsGoingPastADesignThatCannotBeRead(t *testing.T) {
	p := newProject(t, true)
	p.write(t, ".blueline/Bad.ble", "{")
	report, err := Report(p.root, p.root, "", func(design string) (*ble.Document, error) { return LoadDesign(p.root, design) })
	if err != nil {
		t.Fatal(err)
	}
	var bad *DesignReport
	for i, d := range report.Designs {
		if d.Design == "Bad.ble" {
			bad = &report.Designs[i]
		}
	}
	if bad == nil || bad.Error == "" {
		t.Fatalf("designs = %+v, want Bad.ble with an error", report.Designs)
	}
	if report.Totals.Unlinked != 2 || report.Totals.NotInSync() != 1 {
		t.Errorf("totals = %+v, want Home's two screens still listed and the failure counted", report.Totals)
	}
}

func TestUndesignedSkipsLinkedAndIgnoredCode(t *testing.T) {
	p := newProject(t, true)
	for _, f := range []string{"ui/Button.tsx", "ui/Card.tsx", "ui/Card_test.go", "ui/gen/a.go", "ui/skip/b.go", "ui/pathops.go", "ui/[id].go", "other/c.go"} {
		p.write(t, f, "x")
	}
	p.mark(t, "button", "ui/Button.tsx")
	if err := SetUIPaths(p.root, []string{"ui"}); err != nil {
		t.Fatal(err)
	}
	if SetUIPaths(p.root, []string{"../elsewhere"}) == nil || SetCodeIgnored(p.root, p.root, "/etc/passwd", true) == nil {
		t.Fatal("accepted a path outside the project")
	}
	for _, code := range []string{"*_test.go", "ui/pathops.go", "gen", "ui/skip", "[id].go"} {
		if err := SetCodeIgnored(p.root, p.root, code, true); err != nil {
			t.Fatal(err)
		}
	}
	f, err := Load(p.root)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Undesigned(p.root, f)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"ui/Card.tsx"}; !slices.Equal(got, want) {
		t.Fatalf("undesigned = %v, want %v", got, want)
	}

	if err := SetCodeIgnored(p.root, p.root, "ui/skip", false); err != nil {
		t.Fatal(err)
	}
	f, _ = Load(p.root)
	if got, _ := Undesigned(p.root, f); !slices.Contains(got, "ui/skip/b.go") {
		t.Fatalf("undesigned = %v, want ui/skip/b.go back after un-ignoring", got)
	}
}

func TestIgnoredNodesLeaveTheUnlinkedList(t *testing.T) {
	p := newProject(t, true)
	p.write(t, ".blueline/More.ble", `{"version":"1","children":[{"id":"settings","type":"frame","name":"Settings","width":100,"height":100}]}`)
	if err := SetUIPaths(p.root, []string{"src"}); err != nil {
		t.Fatal(err)
	}
	only, err := Report(p.root, p.root, "Home.ble", func(design string) (*ble.Document, error) { return LoadDesign(p.root, design) })
	if err != nil || len(only.Undesigned) != 0 || only.Totals.Undesigned != 0 {
		t.Fatalf("a report for one design lists undesigned code: %+v, %v", only, err)
	}
	if err := SetNodeIgnored(p.root, "More.ble", "settings", true); err != nil {
		t.Fatal(err)
	}
	report, err := Report(p.root, p.root, "", func(design string) (*ble.Document, error) { return LoadDesign(p.root, design) })
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range report.Designs {
		if d.Design == "More.ble" {
			t.Fatalf("More.ble still reported: %+v", d)
		}
	}
}
