package toolhost

// direction.go: the deal_direction tool. A model asked to choose a look makes
// the same choices every time; this deals those choices at random and
// remembers recent deals across all projects so it does not repeat them.

import (
	"blueline/internal/appdata"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// typeClasses is the class table direction.md sends agents to this tool for.
// Every face is on Google Fonts and none is on direction.md's reflex list.
var typeClasses = []struct {
	name  string
	faces []string
}{
	{"Workhorse sans", []string{"Hanken Grotesk", "IBM Plex Sans", "Figtree", "Onest", "Golos Text", "Public Sans", "Albert Sans", "Schibsted Grotesk", "Libre Franklin", "Sofia Sans", "Karla", "Chivo", "Archivo", "Atkinson Hyperlegible", "Commissioner", "Geologica"}},
	{"Grotesk with character", []string{"Host Grotesk", "Familjen Grotesk", "Rethink Sans", "Reddit Sans", "Radio Canada Big", "Bricolage Grotesque", "Epilogue", "Funnel Display", "SUSE", "Red Hat Display"}},
	{"Geometric and rounded", []string{"Jost", "League Spartan", "Lexend", "Afacad", "Urbanist", "Gabarito", "Inclusive Sans", "Varela Round"}},
	{"Condensed and heavy display", []string{"Barlow Condensed", "Sofia Sans Condensed", "Saira Condensed", "Antonio", "Oswald", "Fjalla One", "Teko", "Anybody", "Tektur", "Chakra Petch", "Michroma", "Unbounded"}},
	{"Text serif", []string{"Source Serif 4", "Literata", "Spectral", "Crimson Pro", "Piazzolla", "Petrona", "Brygada 1918", "Vollkorn", "Roboto Serif"}},
	{"Roman and display serif", []string{"EB Garamond", "Cardo", "Castoro", "Alegreya", "Marcellus", "Prata", "Young Serif"}},
	{"High-contrast serif", []string{"Gloock", "Libre Bodoni", "Bodoni Moda", "Rozha One", "Abril Fatface", "Besley"}},
	{"Slab", []string{"Zilla Slab", "Arvo", "Hepta Slab", "Domine", "Solway", "Bitter", "Roboto Slab", "Alfa Slab One"}},
	{"Mono", []string{"IBM Plex Mono", "JetBrains Mono", "Fragment Mono", "Red Hat Mono", "Spline Sans Mono", "Sometype Mono", "Chivo Mono", "Martian Mono", "DM Mono"}},
}

// directionGrounds are the page-colour bands, weighted so light stays the most common
// without being the only one.
var directionGrounds = []struct {
	name   string
	weight int
}{{"light", 45}, {"mid-tone", 15}, {"colour", 15}, {"dark", 25}}

// layoutPremises are shell shapes for a working screen's main view.
var layoutPremises = []string{
	"top bar, one leading object, list beneath",
	"narrow rail of places, wide work area under a row of filters",
	"list on the left, the selected item's detail filling the right",
	"full-width table under a strip of the few figures that matter",
	"columns by stage or status, items moving across them",
	"one centred column: the main object large at the top, its history below",
	"a calendar or timeline grid as the whole screen, detail in a side panel",
	"the document or canvas in the middle, tools on one side and comments on the other",
}

const (
	directionLogSize = 12 // deals kept in the log
	directionAvoid   = 3  // recent deals a new one must differ from
	hueSpacing       = 30 // degrees a hint keeps from the recent ones
	facesPerClass    = 3
	classesDealt     = 3
)

type directionRecord struct {
	Ground  string `json:"ground"`
	HueHint int    `json:"hueHint"`
}

type directionDeal struct {
	BuildRank     int                 `json:"buildRank"`
	Ground        string              `json:"ground"`
	HueHint       int                 `json:"hueHint"`
	TypeClasses   []string            `json:"typeClasses"`
	Faces         map[string][]string `json:"faces"`
	LayoutPremise string              `json:"layoutPremise"`
	Recent        []directionRecord   `json:"recent"` // most recent first, this deal excluded
}

// dealDirection draws a deal. recent is the log, most recent first. A ground
// is not dealt a third time running, and a hue hint keeps hueSpacing degrees
// from the last directionAvoid hints.
func dealDirection(r *rand.Rand, recent []directionRecord) directionDeal {
	last := recent[:min(len(recent), directionAvoid)]
	d := directionDeal{BuildRank: 3 + r.IntN(5), Faces: map[string][]string{}, Recent: recent}

	total := 0
	for _, g := range directionGrounds {
		total += g.weight
	}
	for {
		pick := r.IntN(total)
		for _, g := range directionGrounds {
			if pick -= g.weight; pick < 0 {
				d.Ground = g.name
				break
			}
		}
		if len(last) < 2 || last[0].Ground != d.Ground || last[1].Ground != d.Ground {
			break
		}
	}

	// A uniform hue makes every 30-degree bucket equally likely; at most
	// three hints rule out 180 degrees, so this ends quickly.
	for {
		d.HueHint = r.IntN(360)
		if !slices.ContainsFunc(last, func(p directionRecord) bool { return hueDistance(p.HueHint, d.HueHint) < hueSpacing }) {
			break
		}
	}

	for _, i := range r.Perm(len(typeClasses))[:classesDealt] {
		class := typeClasses[i]
		faces := slices.Clone(class.faces)
		r.Shuffle(len(faces), func(a, b int) { faces[a], faces[b] = faces[b], faces[a] })
		d.TypeClasses = append(d.TypeClasses, class.name)
		d.Faces[class.name] = faces[:facesPerClass]
	}
	d.LayoutPremise = layoutPremises[r.IntN(len(layoutPremises))]
	return d
}

func hueDistance(a, b int) int {
	d := (a - b + 360) % 360
	return min(d, 360-d)
}

// directionLogMu keeps this process's deals from overwriting each other.
var directionLogMu sync.Mutex

func directionLogPath() (string, error) {
	dir, err := appdata.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "directions.json"), nil
}

// dealDirectionTool answers deal_direction. The log holds deals only, never
// what the agent was asked or where.
func (c *toolCall) dealDirectionTool() (any, error) {
	directionLogMu.Lock()
	defer directionLogMu.Unlock()
	path, err := directionLogPath()
	if err != nil {
		return nil, err
	}
	var recent []directionRecord
	raw, err := os.ReadFile(path) //nolint:gosec // G304: Blueline's own data folder
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, fmt.Errorf("read direction log: %w", err)
	default:
		// A damaged log only loses the memory of past deals.
		_ = json.Unmarshal(raw, &recent)
	}
	deal := dealDirection(rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64())), recent) //nolint:gosec // G404: not for security
	log := append([]directionRecord{{Ground: deal.Ground, HueHint: deal.HueHint}}, recent...)
	log = log[:min(len(log), directionLogSize)]
	if raw, err = json.Marshal(log); err == nil {
		err = os.MkdirAll(filepath.Dir(path), 0o700)
	}
	if err == nil {
		err = appdata.WriteFileAtomic(path, raw, 0o600)
	}
	if err != nil {
		return nil, fmt.Errorf("write direction log: %w", err)
	}
	if deal.Recent == nil {
		deal.Recent = []directionRecord{}
	}
	return deal, nil
}
