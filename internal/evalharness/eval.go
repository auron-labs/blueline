// Package evalharness is `blueline-cli eval`: it runs design briefs through a
// local agent, measures what the runs made, and compares two sets of runs side
// by side or in a blind review.
package evalharness

import (
	"blueline/internal/agent"
	"blueline/internal/atomicfile"
	"blueline/internal/ble"
	"blueline/internal/cliexit"
	"blueline/internal/docpath"
	"blueline/internal/fonts"
	"blueline/internal/projects"
	"blueline/internal/rgba"
	"blueline/internal/session"
	"blueline/internal/textfmt"
	"blueline/internal/toolhost"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
)

// Colour thresholds, in OKLCH. A colour below neutralChroma has no hue worth
// naming; an accent is at least accentChroma.
const (
	neutralChroma = 0.01
	accentChroma  = 0.08
)

// The files of an eval folder: a summary of the runs, and in each run's
// folder its measurements, the agent's log and tool calls, and the exported
// frames.
const (
	summaryFile         = "summary.json"
	summaryMarkdownFile = "summary.md"
	metricsFile         = "metrics.json"
	agentLogFile        = "agent.log"
	toolsFile           = "tools.json"
	framesDir           = "frames"
)

// Agent runs a local agent on a design as `blueline-cli agent` does.
type Agent interface {
	// Check reports why the named agent cannot run.
	Check(name string) error
	// Run runs the agent on req.Design, writing its activity to log, and
	// returns the calls it made, the usage it reported, and an error whose
	// cliexit.Code is the run's exit status.
	Run(ctx context.Context, req Request, log *os.File) ([]agent.Call, agent.Usage, error)
}

// Request is one agent run: the design it edits and what it is asked.
type Request struct {
	Design, Prompt string
	Agent, Model   string
}

type evalBrief struct {
	ID     string   `json:"id"`
	Prompt string   `json:"prompt"`
	Tags   []string `json:"tags,omitempty"`
	Seed   string   `json:"seed,omitempty"`
}

type evalFlags struct {
	briefs, out, label string
	agent, model       string
	tags               []string
	trials             int
}

// NewCommand returns the eval command, which runs briefs with runner.
func NewCommand(runner Agent) *cobra.Command {
	var f evalFlags
	cmd := &cobra.Command{
		Use:   "eval --briefs briefs.json --out dir",
		Short: "Run design briefs for quantitative and visual comparison",
		Long: `Runs each brief through a local agent, as the agent command does, in its
own project under --out. Each run keeps its designs, a PNG per top-level frame,
the agent's activity (agent.log) and tool calls (tools.json), and metrics.json:
the skill files read, page and accent colours, fonts, type sizes, radii,
borders and check_design findings. summary.json and summary.md describe the
spread across runs. Compare measurements with eval compare, or prepare a blind
PNG review with eval review.

The briefs file is a JSON list of {"id", "prompt", "tags", "seed"}. An optional
seed is a design to import before the run, relative to the briefs file. Briefs sharing a
"pair:<name>" tag are the same request; the summary says whether their runs
differ.`,
		Example: `  blueline-cli eval --briefs internal/evalharness/testdata/eval-briefs.json --tags daily --out eval/base --label main
  blueline-cli eval compare eval/base eval/next`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			ctx, stop := cliexit.InterruptContext(context.Background())
			defer stop()
			return runEval(ctx, runner, f)
		},
	}
	cmd.Flags().StringVar(&f.briefs, "briefs", "", "JSON file of briefs")
	cmd.Flags().StringVar(&f.out, "out", "", "folder for the runs and summary; must be new or empty")
	cmd.Flags().StringVar(&f.label, "label", "", "name for this set of runs in the summary (default: the --out folder's name)")
	cmd.Flags().StringSliceVar(&f.tags, "tags", nil, "run only briefs with one of these tags")
	cmd.Flags().IntVar(&f.trials, "trials", 1, "runs per brief")
	cmd.Flags().StringVar(&f.agent, "agent", "", "local agent to use, as listed by agent --list-agents")
	cmd.Flags().StringVar(&f.model, "model", "", "model, as listed by agent --list-models")
	_ = cmd.MarkFlagRequired("briefs")
	_ = cmd.MarkFlagRequired("out")
	cmd.AddCommand(&cobra.Command{
		Use:   "compare <dirA> <dirB>",
		Short: "Print two eval summaries side by side",
		Args:  cobra.ExactArgs(2),
		RunE: func(_ *cobra.Command, args []string) error {
			a, errA := readSummary(args[0])
			b, errB := readSummary(args[1])
			if err := errors.Join(errA, errB); err != nil {
				return cliexit.Fail("eval compare", err)
			}
			printComparison(a, b)
			return nil
		},
	}, &cobra.Command{
		Use:   "measure <dir>",
		Short: "Measure an eval's runs again with this build's checks",
		Long: `Measures each run in an eval folder again, as this build would, and rewrites
its metrics.json, summary.json and summary.md. The agent is not run. Use it to
compare runs made by an older build with this build's findings.`,
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			path, err := remeasure(args[0])
			if err != nil {
				return cliexit.Fail("eval measure", err)
			}
			fmt.Println(path)
			return nil
		},
	})
	cmd.AddCommand(newEvalReviewCmd())
	return cmd
}

var briefID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

func readBriefs(path string, tags []string) ([]evalBrief, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // G304: the person running the command names this file
	if err != nil {
		return nil, fmt.Errorf("read briefs: %w", err)
	}
	var all []evalBrief
	if err := json.Unmarshal(raw, &all); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	seen := map[string]bool{}
	var briefs []evalBrief
	for _, b := range all {
		switch {
		case !briefID.MatchString(b.ID):
			return nil, fmt.Errorf("%s: brief id %q must be lowercase letters, digits and hyphens", path, b.ID)
		case seen[b.ID]:
			return nil, fmt.Errorf("%s: brief id %q appears twice", path, b.ID)
		case strings.TrimSpace(b.Prompt) == "":
			return nil, fmt.Errorf("%s: brief %q has no prompt", path, b.ID)
		}
		seen[b.ID] = true
		if len(tags) == 0 || slices.ContainsFunc(b.Tags, func(t string) bool { return slices.Contains(tags, t) }) {
			briefs = append(briefs, b)
		}
	}
	if len(briefs) == 0 {
		return nil, fmt.Errorf("%s: no briefs match", path)
	}
	return briefs, nil
}

func runEval(ctx context.Context, runner Agent, f evalFlags) error {
	if f.trials < 1 {
		return cliexit.Misuse("eval", "--trials must be at least 1")
	}
	briefs, err := readBriefs(f.briefs, f.tags)
	if err != nil {
		return cliexit.Misuse("eval", "%v", err)
	}
	if err := requireEmpty(f.out); errors.Is(err, errNotEmpty) {
		return cliexit.Misuse("eval", "%v; choose a new --out folder", err)
	} else if err != nil {
		return cliexit.Fail("eval", err)
	}
	out, err := filepath.Abs(f.out)
	if err != nil {
		return cliexit.Fail("eval", err)
	}
	// Fail before the first run rather than on every run.
	if err := runner.Check(f.agent); err != nil {
		return cliexit.Fail("eval", err)
	}

	var runs []runMetrics
	total, done := len(briefs)*f.trials, 0
	var interrupted error
runs:
	for _, b := range briefs {
		for trial := 1; trial <= f.trials; trial++ {
			done++
			fmt.Fprintf(os.Stderr, "eval: [%d/%d] %s, trial %d\n", done, total, b.ID, trial)
			m, err := evalRun(ctx, runner, f, b, trial, filepath.Join(out, runName(b.ID, trial)))
			if err != nil {
				fmt.Fprintf(os.Stderr, "eval: %s, trial %d: %v\n", b.ID, trial, err)
			}
			if m != nil {
				runs = append(runs, *m)
			}
			if ctx.Err() != nil {
				interrupted = cliexit.StatusError(cliexit.Interrupted)
				break runs
			}
		}
	}

	md, err := writeSummary(out, summarise(cmp.Or(f.label, filepath.Base(out)), f, runs))
	if err != nil {
		return cliexit.Fail("eval", err)
	}
	fmt.Println(md)
	return interrupted
}

// errNotEmpty is requireEmpty's answer for a folder with files in it.
var errNotEmpty = errors.New("is not empty")

// requireEmpty fails unless dir is missing or empty, as an output folder must
// be.
func requireEmpty(dir string) error {
	entries, err := os.ReadDir(dir)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil
	case err != nil:
		return fmt.Errorf("check output folder: %w", err)
	case len(entries) > 0:
		return fmt.Errorf("%s %w", dir, errNotEmpty)
	}
	return nil
}

// runName names the folder of a brief's trial, and the run in summaries.
func runName(brief string, trial int) string { return fmt.Sprintf("%s-%d", brief, trial) }

// writeSummary writes summary.json and summary.md into dir and returns the
// path of summary.md.
func writeSummary(dir string, summary evalSummary) (string, error) {
	if err := atomicfile.WriteJSON(filepath.Join(dir, summaryFile), summary, 0o644); err != nil {
		return "", err
	}
	md := filepath.Join(dir, summaryMarkdownFile)
	if err := os.WriteFile(md, []byte(summary.markdown()), 0o644); err != nil { //nolint:gosec // G306: a report the person asked for
		return "", fmt.Errorf("write summary.md: %w", err)
	}
	return md, nil
}

// remeasure updates the design measurements and keeps the evidence from the agent run.
func remeasure(dir string) (string, error) {
	old, err := readSummary(dir)
	if err != nil {
		return "", err
	}
	var runs []runMetrics
	for _, r := range old.Runs {
		runDir := filepath.Join(dir, r.name())
		before, err := readRunMetrics(runDir)
		if err != nil {
			return "", err
		}
		m, err := measureProject(runDir)
		if err != nil {
			return "", fmt.Errorf("%s: %w", runDir, err)
		}
		m.Brief, m.Trial, m.Tags, m.Exit = before.Brief, before.Trial, before.Tags, before.Exit
		m.Prompt, m.Seed, m.SkillsRead, m.Activity = before.Prompt, before.Seed, before.SkillsRead, before.Activity
		if m.Activity == nil {
			raw, err := os.ReadFile(filepath.Join(runDir, toolsFile)) //nolint:gosec // G304: in the named eval folder
			if err == nil {
				var calls []agent.Call
				if err := json.Unmarshal(raw, &calls); err != nil {
					return "", fmt.Errorf("%s/tools.json: %w", runDir, err)
				}
				m.Activity = &runActivity{ToolCalls: len(calls)}
			} else if !errors.Is(err, os.ErrNotExist) {
				return "", fmt.Errorf("read tool calls: %w", err)
			}
		}
		if err := atomicfile.WriteJSON(filepath.Join(runDir, metricsFile), m, 0o644); err != nil {
			return "", err
		}
		runs = append(runs, *m)
	}
	return writeSummary(dir, summarise(old.Label, evalFlags{agent: old.Agent, model: old.Model}, runs))
}

func readRunMetrics(dir string) (runMetrics, error) {
	path := filepath.Join(dir, metricsFile)
	var m runMetrics
	raw, err := os.ReadFile(path) //nolint:gosec // G304: inside the named eval folder
	if err == nil {
		err = json.Unmarshal(raw, &m)
	}
	if err != nil {
		return m, fmt.Errorf("%s: %w", path, err)
	}
	return m, nil
}

// evalRun runs one brief in a new project at dir and measures what it made. A
// run whose agent failed is still measured: what it saved is part of the
// result. It returns nil metrics only when there was nothing to measure.
func evalRun(ctx context.Context, runner Agent, f evalFlags, b evalBrief, trial int, dir string) (*runMetrics, error) {
	if err := os.MkdirAll(filepath.Join(dir, docpath.DesignDirName), 0o755); err != nil { //nolint:gosec // G301: ordinary output folder
		return nil, fmt.Errorf("create run folder: %w", err)
	}
	logFile, err := os.Create(filepath.Join(dir, agentLogFile)) //nolint:gosec // G304: inside the folder the person chose
	if err != nil {
		return nil, fmt.Errorf("create agent log: %w", err)
	}
	defer func() { _ = logFile.Close() }()
	design := filepath.Join(dir, docpath.DesignDirName, b.ID+docpath.DocumentExt)
	if b.Seed != "" {
		seed := b.Seed
		if !filepath.IsAbs(seed) {
			seed = filepath.Join(filepath.Dir(f.briefs), seed)
		}
		design, err = projects.ImportDesign(projects.Project{Path: dir}, seed)
		if err != nil {
			return nil, fmt.Errorf("import seed %s: %w", b.Seed, err)
		}
	}
	calls, usage, err := runner.Run(ctx, Request{Design: design, Prompt: b.Prompt, Agent: f.agent, Model: f.model}, logFile)
	code := cliexit.Code(err)
	if err := atomicfile.WriteJSON(filepath.Join(dir, toolsFile), calls, 0o644); err != nil {
		return nil, err
	}
	if _, err := os.Stat(design); err != nil {
		return nil, fmt.Errorf("the agent saved no design (exit %d); see %s", code, logFile.Name())
	}
	var errs []error
	if code != 0 {
		errs = append(errs, fmt.Errorf("the agent exited with status %d; see %s", code, logFile.Name()))
	}
	if _, err := toolhost.ExportProjectForAgents(design, filepath.Join(dir, framesDir), 1); err != nil { //nolint:contextcheck // export loads fonts without a request context
		errs = append(errs, fmt.Errorf("export: %w", err))
	}
	m, err := measureProject(dir) //nolint:contextcheck // measuring loads fonts without a request context
	if err != nil {
		return nil, errors.Join(append(errs, err)...)
	}
	m.Brief, m.Trial, m.Tags, m.Exit = b.ID, trial, b.Tags, code
	m.Prompt, m.Seed = b.Prompt, b.Seed
	m.SkillsRead = skillsRead(calls)
	m.Activity = &runActivity{ToolCalls: len(calls), Usage: usage}
	if err := atomicfile.WriteJSON(filepath.Join(dir, metricsFile), m, 0o644); err != nil {
		errs = append(errs, err)
	}
	return m, errors.Join(errs...)
}

type colourMetric struct {
	Hex       string  `json:"hex"`
	Lightness float64 `json:"lightness"` // OKLCH, 0 to 100
	Chroma    float64 `json:"chroma"`    // OKLCH, 0 to about 0.4
	Hue       float64 `json:"hue"`       // OKLCH degrees; meaningless below neutralChroma
}

func colourOf(hex string) colourMetric {
	colour, _ := rgba.ParseHex(hex)
	l, c, h := colour.OKLCH()
	return colourMetric{Hex: hex, Lightness: ble.RoundTo(l*100, 1), Chroma: ble.RoundTo(c, 3), Hue: math.Round(h)}
}

type accentMetric struct {
	colourMetric
	AreaShare float64 `json:"areaShare"` // of all solid-filled area, overlaps counted twice
}

type runActivity struct {
	ToolCalls int         `json:"toolCalls"`
	Usage     agent.Usage `json:"usage,omitzero"`
}

type runMetrics struct {
	Brief      string   `json:"brief"`
	Prompt     string   `json:"prompt,omitempty"`
	Seed       string   `json:"seed,omitempty"`
	Trial      int      `json:"trial"`
	Tags       []string `json:"tags,omitempty"`
	Exit       int      `json:"exit"` // the agent run's exit status
	Designs    []string `json:"designs"`
	SkillsRead []string `json:"skillsRead"`
	// Pages is the fill of each top-level frame; an unfilled one counts as
	// white, which is what exports flatten it on.
	Pages               []colourMetric `json:"pages"`
	Accent              *accentMetric  `json:"accent,omitempty"`
	Fonts               []string       `json:"fonts"`
	FallbackFonts       []string       `json:"fallbackFonts"` // requested but drawn in the fallback face
	FontSizes           []float64      `json:"fontSizes"`
	CornerRadii         []float64      `json:"cornerRadii"`
	StrokedFrameShare   float64        `json:"strokedFrameShare"` // of frames below the top level
	NestedStrokedFrames int            `json:"nestedStrokedFrames"`
	Findings            map[string]int `json:"findings"` // check_design findings by kind
	Advisory            int            `json:"advisory"` // findings for review in context
	Activity            *runActivity   `json:"activity,omitempty"`
}

// measureProject takes the metrics of every design (not design system or
// library) in the project at dir. Fonts are loaded first, as an export does,
// so a fallback means the family could not be found at all.
func measureProject(dir string) (*runMetrics, error) {
	designs, err := projects.DiscoverDesigns(projects.Project{Path: dir})
	if err != nil {
		return nil, err
	}
	m := &runMetrics{Findings: map[string]int{}, Designs: []string{}, SkillsRead: []string{}, Pages: []colourMetric{}, Fonts: []string{}, FallbackFonts: []string{}}
	uses, area := map[string]int{}, map[string]float64{}
	frames, stroked := 0, 0
	for _, d := range designs {
		if d.Err != nil {
			return nil, fmt.Errorf("%s: %w", d.Path, d.Err)
		}
		if d.System || d.Library || d.Art {
			continue
		}
		s, err := session.Load(d.Path)
		if err != nil {
			return nil, err
		}
		m.Designs = append(m.Designs, d.RelPath())
		st := s.Layout().StyleStats()
		for _, hex := range st.PageFills {
			m.Pages = append(m.Pages, colourOf(cmp.Or(hex, "#ffffff")))
		}
		for hex, n := range st.ColourUses {
			uses[hex] += n
			area[hex] += st.ColourArea[hex]
		}
		m.FontSizes = append(m.FontSizes, st.FontSizes...)
		m.CornerRadii = append(m.CornerRadii, st.CornerRadii...)
		frames += st.Frames
		stroked += st.StrokedFrames
		m.NestedStrokedFrames += st.NestedStrokedFrames
		for _, u := range s.Doc.FontUses() {
			family := ""
			if stack := fonts.Families(u.Family); len(stack) > 0 {
				family = stack[0]
			}
			m.Fonts = append(m.Fonts, family)
		}
		for _, u := range s.MissingFonts() {
			m.FallbackFonts = append(m.FallbackFonts, u.Family)
		}
		for _, finding := range s.CheckFindings() {
			m.Findings[finding.Kind]++
			if finding.Advisory {
				m.Advisory++
			}
		}
	}
	m.Fonts, m.FallbackFonts = distinctFold(m.Fonts), distinctFold(m.FallbackFonts)
	slices.Sort(m.FontSizes)
	slices.Sort(m.CornerRadii)
	m.FontSizes, m.CornerRadii = slices.Compact(m.FontSizes), slices.Compact(m.CornerRadii)
	if frames > 0 {
		m.StrokedFrameShare = ble.RoundTo(float64(stroked)/float64(frames), 2)
	}

	// The accent is the saturated colour on the most layers; ties go to the
	// larger area, then the hex, so the choice does not depend on map order.
	var accent string
	var totalArea float64
	for _, hex := range slices.Sorted(maps.Keys(uses)) {
		totalArea += area[hex]
		if colourOf(hex).Chroma < accentChroma {
			continue
		}
		if accent == "" || uses[hex] > uses[accent] || uses[hex] == uses[accent] && area[hex] > area[accent] {
			accent = hex
		}
	}
	if accent != "" {
		m.Accent = &accentMetric{colourMetric: colourOf(accent)}
		if totalArea > 0 {
			m.Accent.AreaShare = ble.RoundTo(area[accent]/totalArea, 3)
		}
	}
	return m, nil
}

// distinctFold drops repeats that differ only in case, keeping the first
// spelling, and sorts the result.
func distinctFold(values []string) []string {
	var out []string
	for _, v := range values {
		if v != "" && !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, v) }) {
			out = append(out, v)
		}
	}
	slices.Sort(out)
	if out == nil {
		return []string{}
	}
	return out
}

// skillsRead lists the skill files the agent read, in order, without repeats.
// read_skill with no path reads the index, SKILL.md.
func skillsRead(calls []agent.Call) []string {
	read := []string{}
	for _, c := range calls {
		if c.Tool() != "read_skill" || c.Status == agent.ToolFailed {
			continue
		}
		var in struct {
			Path string `json:"path"`
		}
		_ = json.Unmarshal([]byte(c.Input), &in)
		if path := cmp.Or(in.Path, "SKILL.md"); !slices.Contains(read, path) {
			read = append(read, path)
		}
	}
	return read
}

// pageColour is the run's most common page fill, nil when it made no frames.
func (m runMetrics) pageColour() *colourMetric {
	var best *colourMetric
	count := map[string]int{}
	for i, p := range m.Pages {
		count[p.Hex]++
		if best == nil || count[p.Hex] > count[best.Hex] {
			best = &m.Pages[i]
		}
	}
	return best
}

// pageBand names a page colour by lightness and hue bucket, coarse enough that
// two runs in the same band look alike at a glance.
func pageBand(c *colourMetric) string {
	if c == nil {
		return "none"
	}
	tone := "light"
	switch {
	case c.Lightness < 40:
		tone = "dark"
	case c.Lightness < 85:
		tone = "mid"
	}
	if c.Chroma < neutralChroma {
		return tone + " neutral"
	}
	return tone + " " + hueBucket(c.Hue)
}

func hueBucket(h float64) string {
	b := int(h/30) * 30 % 360
	return fmt.Sprintf("%d-%d", b, b+30)
}

// warmNearWhite detects a very light page with a trace of yellow-orange.
func warmNearWhite(c *colourMetric) bool {
	return c != nil && c.Lightness > 90 && c.Chroma >= 0.004 && c.Hue >= 50 && c.Hue <= 105
}

type runSummary struct {
	Brief     string       `json:"brief"`
	Trial     int          `json:"trial"`
	Exit      int          `json:"exit"`
	PageBand  string       `json:"pageBand"`
	AccentHue string       `json:"accentHue"`
	Fonts     []string     `json:"fonts"`
	Findings  int          `json:"findings"`
	Advisory  int          `json:"advisory"`
	Activity  *runActivity `json:"activity,omitempty"`
}

func (r runSummary) name() string { return runName(r.Brief, r.Trial) }

type evalSummary struct {
	Label        string         `json:"label"`
	Agent        string         `json:"agent,omitempty"`
	Model        string         `json:"model,omitempty"`
	Runs         []runSummary   `json:"runs"`
	FailedRuns   int            `json:"failedRuns"`
	PageBands    map[string]int `json:"pageBands"`    // runs per page-colour band
	AccentHues   map[string]int `json:"accentHues"`   // runs per 30-degree accent hue bucket, or "none"
	FontFamilies map[string]int `json:"fontFamilies"` // runs using each family
	// WarmNearWhite and Inter are the shares of runs on a warm near-white page and using Inter.
	WarmNearWhite float64 `json:"warmNearWhite"`
	Inter         float64 `json:"inter"`
	// Spread is the mean, over page band, accent hue and font family, of
	// distinct values divided by runs, each capped at 1. Higher is more varied.
	Spread float64 `json:"spread"`
	// Pairs says, for each "pair:<name>" tag, whether its runs differ in page
	// band or accent hue.
	Pairs      map[string]bool `json:"pairs,omitempty"`
	SkillReads map[string]int  `json:"skillReads"` // runs that read each skill file
	Findings   map[string]int  `json:"findings"`   // check_design findings by kind, all runs
	Advisory   int             `json:"advisory"`   // advisory findings, all runs
}

func summarise(label string, f evalFlags, runs []runMetrics) evalSummary {
	s := evalSummary{
		Label: label, Agent: f.agent, Model: f.model, Runs: []runSummary{},
		PageBands: map[string]int{}, AccentHues: map[string]int{}, FontFamilies: map[string]int{},
		SkillReads: map[string]int{}, Findings: map[string]int{},
	}
	type look struct{ band, hue string }
	pairs := map[string][]look{}
	warm, inter := 0, 0
	for _, m := range runs {
		page := m.pageColour()
		r := runSummary{Brief: m.Brief, Trial: m.Trial, Exit: m.Exit, PageBand: pageBand(page), AccentHue: "none", Fonts: m.Fonts, Advisory: m.Advisory, Activity: m.Activity}
		s.Advisory += m.Advisory
		if m.Accent != nil {
			r.AccentHue = hueBucket(m.Accent.Hue)
		}
		if m.Exit != 0 {
			s.FailedRuns++
		}
		s.PageBands[r.PageBand]++
		s.AccentHues[r.AccentHue]++
		for _, font := range m.Fonts {
			s.FontFamilies[font]++
		}
		if warmNearWhite(page) {
			warm++
		}
		if slices.ContainsFunc(m.Fonts, func(f string) bool { return strings.EqualFold(f, "Inter") }) {
			inter++
		}
		for _, file := range m.SkillsRead {
			s.SkillReads[file]++
		}
		for kind, n := range m.Findings {
			s.Findings[kind] += n
			r.Findings += n
		}
		for _, tag := range m.Tags {
			if name, ok := strings.CutPrefix(tag, "pair:"); ok {
				pairs[name] = append(pairs[name], look{r.PageBand, r.AccentHue})
			}
		}
		s.Runs = append(s.Runs, r)
	}
	if n := float64(len(runs)); n > 0 {
		share := func(k int) float64 { return ble.RoundTo(float64(k)/n, 2) }
		s.WarmNearWhite, s.Inter = share(warm), share(inter)
		spread := 0.0
		for _, distinct := range []int{len(s.PageBands), len(s.AccentHues), len(s.FontFamilies)} {
			spread += math.Min(1, float64(distinct)/n)
		}
		s.Spread = ble.RoundTo(spread/3, 2)
	}
	for name, looks := range pairs {
		// A tag filter can leave one side of a pair out; that says nothing.
		if len(looks) < 2 {
			continue
		}
		if s.Pairs == nil {
			s.Pairs = map[string]bool{}
		}
		s.Pairs[name] = slices.ContainsFunc(looks, func(l look) bool { return l != looks[0] })
	}
	return s
}

func (s evalSummary) pairsDiffering() string {
	if len(s.Pairs) == 0 {
		return "-"
	}
	n := 0
	for _, differ := range s.Pairs {
		if differ {
			n++
		}
	}
	return fmt.Sprintf("%d of %d", n, len(s.Pairs))
}

// counted renders a tally as "a 3, b 1", largest first.
func counted(m map[string]int) string {
	keys := slices.SortedFunc(maps.Keys(m), func(a, b string) int { return cmp.Or(m[b]-m[a], strings.Compare(a, b)) })
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%s %d", k, m[k])
	}
	return cmp.Or(strings.Join(parts, ", "), "-")
}

func (s evalSummary) markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Eval: %s\n\n", s.Label)
	if s.Agent != "" || s.Model != "" {
		fmt.Fprintf(&b, "Agent %s, model %s.\n\n", cmp.Or(s.Agent, "default"), cmp.Or(s.Model, "default"))
	}
	fmt.Fprintf(&b, "| Measure | Value |\n| --- | --- |\n")
	fmt.Fprintf(&b, "| Runs | %d (%d failed) |\n", len(s.Runs), s.FailedRuns)
	fmt.Fprintf(&b, "| Page-colour bands | %d |\n", len(s.PageBands))
	fmt.Fprintf(&b, "| Accent hue buckets | %d |\n", len(s.AccentHues))
	fmt.Fprintf(&b, "| Font families | %d |\n", len(s.FontFamilies))
	fmt.Fprintf(&b, "| Warm near-white page | %s |\n", textfmt.Percent(s.WarmNearWhite))
	fmt.Fprintf(&b, "| Using Inter | %s |\n", textfmt.Percent(s.Inter))
	fmt.Fprintf(&b, "| Spread | %.2f |\n", s.Spread)
	fmt.Fprintf(&b, "| Repeated briefs that differ | %s |\n", s.pairsDiffering())
	fmt.Fprintf(&b, "| Advisory findings | %d |\n\n", s.Advisory)
	fmt.Fprintf(&b, "Spread is the mean, over page band, accent hue and font family, of distinct values per run, each capped at 1.\n\n")
	fmt.Fprintf(&b, "- Page bands: %s\n- Accent hues: %s\n- Fonts: %s\n- Skill files read: %s\n- Findings: %s\n\n",
		counted(s.PageBands), counted(s.AccentHues), counted(s.FontFamilies), counted(s.SkillReads), counted(s.Findings))
	fmt.Fprintf(&b, "| Run | Exit | Page | Accent | Fonts | Findings | Advisory |\n| --- | --- | --- | --- | --- | --- | --- |\n")
	for _, r := range s.Runs {
		fmt.Fprintf(&b, "| %s | %d | %s | %s | %s | %d | %d |\n", r.name(), r.Exit, r.PageBand, r.AccentHue, strings.Join(r.Fonts, ", "), r.Findings, r.Advisory)
	}
	fmt.Fprint(&b, "\n## Agent activity\n\n| Run | Tool calls | Input tokens | Output tokens |\n| --- | --- | --- | --- |\n")
	for _, r := range s.Runs {
		calls, input, output := "-", "-", "-"
		if a := r.Activity; a != nil {
			calls = strconv.Itoa(a.ToolCalls)
			if a.Usage.InputTokens > 0 {
				input = strconv.FormatInt(a.Usage.InputTokens, 10)
			}
			if a.Usage.OutputTokens > 0 {
				output = strconv.FormatInt(a.Usage.OutputTokens, 10)
			}
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", r.name(), calls, input, output)
	}
	return b.String()
}

func readSummary(dir string) (evalSummary, error) {
	var s evalSummary
	raw, err := os.ReadFile(filepath.Join(dir, summaryFile)) //nolint:gosec // G304: the person running the command names this folder
	if err != nil {
		return s, fmt.Errorf("read summary: %w", err)
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		return s, fmt.Errorf("%s: %w", dir, err)
	}
	seen := map[string]bool{}
	for _, r := range s.Runs {
		key := r.name()
		if !briefID.MatchString(r.Brief) || r.Trial < 1 || seen[key] {
			return s, fmt.Errorf("%s: invalid or duplicate run %q", dir, r.name())
		}
		seen[key] = true
	}
	return s, nil
}

func printComparison(a, b evalSummary) {
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	row := func(name string, va, vb any) { fmt.Fprintf(w, "%s\t%v\t%v\n", name, va, vb) }
	row("", a.Label, b.Label)
	row("runs", len(a.Runs), len(b.Runs))
	row("failed runs", a.FailedRuns, b.FailedRuns)
	row("page-colour bands", len(a.PageBands), len(b.PageBands))
	row("accent hue buckets", len(a.AccentHues), len(b.AccentHues))
	row("font families", len(a.FontFamilies), len(b.FontFamilies))
	row("warm near-white page", textfmt.Percent(a.WarmNearWhite), textfmt.Percent(b.WarmNearWhite))
	row("using Inter", textfmt.Percent(a.Inter), textfmt.Percent(b.Inter))
	row("spread", fmt.Sprintf("%.2f", a.Spread), fmt.Sprintf("%.2f", b.Spread))
	row("repeated briefs that differ", a.pairsDiffering(), b.pairsDiffering())
	row("advisory findings", a.Advisory, b.Advisory)
	tally := func(title string, ma, mb map[string]int) {
		keys := append(slices.Collect(maps.Keys(ma)), slices.Collect(maps.Keys(mb))...)
		slices.Sort(keys)
		for _, k := range slices.Compact(keys) {
			row(title+" "+k, ma[k], mb[k])
		}
	}
	tally("finding", a.Findings, b.Findings)
	tally("read", a.SkillReads, b.SkillReads)
	_ = w.Flush()
}
