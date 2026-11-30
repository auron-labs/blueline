package implementation

import (
	"blueline/internal/ble"
	"errors"
	"testing"
)

func TestReportCountsLinksAndLeavesOutAnnotations(t *testing.T) {
	p := newProject(t, true)
	p.write(t, ".blueline/More.ble", `{"version":"1","children":[
		{"id":"settings","type":"frame","name":"Settings","width":100,"height":100},
		{"id":"caption","type":"text","content":"A note"}]}`)
	p.mark(t, "button", "src/Button.tsx")
	p.mark(t, "home", "src/Button.tsx")
	p.write(t, "src/Button.tsx", "changed\n")

	report, err := Report(p.root, "", func(design string) (*ble.Document, error) { return LoadDesign(p.root, design) })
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
	if _, err := Report(p.root, "", func(design string) (*ble.Document, error) { return LoadDesign(p.root, design) }); !errors.Is(err, ErrNotEnabled) {
		t.Fatalf("err = %v, want ErrNotEnabled", err)
	}
}

func TestReportKeepsGoingPastADesignThatCannotBeRead(t *testing.T) {
	p := newProject(t, true)
	p.write(t, ".blueline/Bad.ble", "{")
	report, err := Report(p.root, "", func(design string) (*ble.Document, error) { return LoadDesign(p.root, design) })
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
