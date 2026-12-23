package cli

import (
	"blueline/internal/atomicfile"
	"cmp"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

func newEvalReviewCmd() *cobra.Command {
	var out string
	cmd := &cobra.Command{
		Use:   "review <dirA> <dirB> --out dir",
		Short: "Prepare a blind review of PNGs from matched eval runs",
		Args:  cobra.ExactArgs(2),
		RunE: func(_ *cobra.Command, args []string) error {
			path, err := writeEvalReview(args[0], args[1], out)
			if err != nil {
				return failed("eval review", err)
			}
			fmt.Println(path)
			return nil
		},
	}
	cmd.Flags().StringVar(&out, "out", "", "new or empty folder for the review and separate answer key")
	_ = cmd.MarkFlagRequired("out")
	return cmd
}

type reviewSources struct {
	Run string `json:"run"`
	A   string `json:"a"`
	B   string `json:"b"`
}

type reviewPair struct {
	Name    string
	Prompt  string
	A, B    []string // paths relative to the review page
	Sources reviewSources
}

func writeEvalReview(dirA, dirB, out string) (string, error) {
	if out == "" {
		return "", errors.New("an output folder is required")
	}
	if entries, err := os.ReadDir(out); err == nil && len(entries) != 0 {
		return "", fmt.Errorf("%s is not empty", out)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("check review output folder: %w", err)
	}
	a, errA := readSummary(dirA)
	b, errB := readSummary(dirB)
	if err := errors.Join(errA, errB); err != nil {
		return "", err
	}

	var pairs []reviewPair
	runsB := make(map[string]bool, len(b.Runs))
	for _, run := range b.Runs {
		runsB[run.name()] = true
	}
	for _, run := range a.Runs {
		name := run.name()
		if !runsB[name] {
			continue
		}
		first, second := filepath.Join(dirA, name), filepath.Join(dirB, name)
		ma, errA := readRunMetrics(first)
		mb, errB := readRunMetrics(second)
		if err := errors.Join(errA, errB); err != nil {
			return "", err
		}
		if ma.Prompt != "" && mb.Prompt != "" && (ma.Prompt != mb.Prompt || ma.Seed != mb.Seed) {
			return "", fmt.Errorf("%s has different prompts or seeds", name)
		}

		if rand.IntN(2) == 0 { //nolint:gosec // G404: shuffled presentation order only
			first, second = second, first
		}
		pairs = append(pairs, reviewPair{
			Name: name, Prompt: cmp.Or(ma.Prompt, mb.Prompt),
			Sources: reviewSources{Run: name, A: first, B: second},
		})
	}
	if len(pairs) == 0 {
		return "", errors.New("no runs match by brief id and trial")
	}
	if len(pairs) != len(a.Runs) || len(pairs) != len(b.Runs) {
		fmt.Fprintf(os.Stderr, "eval review: matched %d runs, omitted %d from the first directory and %d from the second\n",
			len(pairs), len(a.Runs)-len(pairs), len(b.Runs)-len(pairs))
	}

	reviewDir := filepath.Join(out, "review")
	if err := os.MkdirAll(reviewDir, 0o755); err != nil { //nolint:gosec // G301: a report the person asked for
		return "", fmt.Errorf("create review folder: %w", err)
	}
	key := make([]reviewSources, 0, len(pairs))
	for i := range pairs {
		pair := &pairs[i]
		imagesA, err := copyReviewPNGs(pair.Sources.A, reviewDir, pair.Name, "A")
		if err != nil {
			return "", err
		}
		imagesB, err := copyReviewPNGs(pair.Sources.B, reviewDir, pair.Name, "B")
		if err != nil {
			return "", err
		}
		pair.A, pair.B = imagesA, imagesB
		key = append(key, pair.Sources)
	}

	var page strings.Builder
	if err := reviewPage.Execute(&page, pairs); err != nil {
		return "", fmt.Errorf("render review: %w", err)
	}
	if err := atomicfile.WriteJSON(filepath.Join(out, "answer-key.json"), key, 0o644); err != nil {
		return "", err
	}
	index := filepath.Join(reviewDir, "index.html")
	if err := os.WriteFile(index, []byte(page.String()), 0o644); err != nil { //nolint:gosec // G306: a report the person asked for
		return "", fmt.Errorf("write review page: %w", err)
	}
	return index, nil
}

func copyReviewPNGs(run, reviewDir, name, side string) ([]string, error) {
	var images []string
	frames := filepath.Join(run, "frames")
	err := filepath.WalkDir(frames, func(path string, entry fs.DirEntry, err error) error {
		if path == frames && errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !entry.Type().IsRegular() || !strings.EqualFold(filepath.Ext(entry.Name()), ".png") {
			return nil
		}
		image := filepath.Join(name, side, fmt.Sprintf("%02d.png", len(images)+1))
		dest := filepath.Join(reviewDir, image)
		if len(images) == 0 {
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil { //nolint:gosec // G301: a report the person asked for
				return fmt.Errorf("create review image folder: %w", err)
			}
		}
		raw, err := os.ReadFile(path) //nolint:gosec // G304: an exported PNG inside the named eval folder
		if err != nil {
			return fmt.Errorf("read exported PNG: %w", err)
		}
		if err := os.WriteFile(dest, raw, 0o644); err != nil { //nolint:gosec // G306: a copy of an exported PNG
			return fmt.Errorf("copy exported PNG to review: %w", err)
		}
		images = append(images, filepath.ToSlash(image))
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("collect review PNGs from %s: %w", run, err)
	}
	return images, nil
}

var reviewPage = template.Must(template.New("review").Parse(`<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Blind design review</title>
<style>
body { font: 1rem/1.5 system-ui, sans-serif; margin: 2rem; }
section { border-top: 1px solid #888; margin-block: 2rem; }
.pair { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 1.5rem; }
img { max-width: 100%; height: auto; vertical-align: middle; }
figure { margin: 0 0 1rem; }
.prompt { white-space: pre-wrap; }
</style>
<h1>Blind design review</h1>
<p>Record a preference for each trial (A, B or tie) and a brief reason. Open any image to inspect it at full size. Judge whether either design is ready to ship and name any blockers.</p>
<ul>
<li>Coverage. Are the requested screens, content and states present?</li>
<li>Task. Can someone find the primary object, decision and next action?</li>
<li>Composition. Do proportions, hierarchy, grouping and rhythm guide the eye?</li>
<li>Typography. Is the type legible, intentional and appropriate for its roles?</li>
<li>Identity. Does it fit the product, platform and any established system?</li>
<li>Content. Do examples, images and wording support the task?</li>
<li>Coherence. Do related screens belong together and carry the flow?</li>
<li>Ship. What would block handing this design to the team?</li>
</ul>
{{range .}}
<section>
<h2>{{.Name}}</h2>
{{with .Prompt}}<p class="prompt">{{.}}</p>{{end}}
<div class="pair">
<div><h3>A</h3>{{template "frames" .A}}</div>
<div><h3>B</h3>{{template "frames" .B}}</div>
</div>
</section>
{{end}}
</html>
{{define "frames"}}{{range .}}<figure><a href="{{.}}"><img loading="lazy" src="{{.}}" alt="Full-size screen"></a></figure>
{{else}}<p>No screens exported.</p>{{end}}{{end}}`))
