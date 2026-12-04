package ble

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
)

func parseDuplicateDoc(t *testing.T, src string) *Document {
	t.Helper()
	d, err := Parse(strings.NewReader(src), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func detectInDocs(docs ...*Document) []ComponentCandidate {
	inputs := make([]SubtreeIndexInput, len(docs))
	for i, doc := range docs {
		inputs[i] = SubtreeIndexInput{FilePath: string(rune('a'+i)) + ".ble", Index: NewSubtreeIndex(doc)}
	}
	return DetectComponentCandidates(inputs)
}

func cardJSON(id, title, icon, padding string, x, y, width, height int) string {
	return `{"id":"` + id + `","type":"frame","name":"Card ` + id + `","x":` + itoa(x) + `,"y":` + itoa(y) + `,"width":` + itoa(width) + `,"height":` + itoa(height) + `,"fill":"#ffffff","padding":` + padding + `,"layout":"vertical","children":[
		{"id":"` + id + `-title","type":"text","content":"` + title + `","fontSize":16,"fill":"#111111"},
		{"id":"` + id + `-icon","type":"icon","icon":"` + icon + `","library":"lucide","x":4,"y":5,"width":16,"height":16},
		{"id":"` + id + `-value","type":"text","content":"Value","fontSize":12,"fill":"#666666"}]}`
}

func itoa(v int) string { return strconv.Itoa(v) }

func twoCardDocument(t *testing.T, mutate func(card string, first bool) string) *Document {
	t.Helper()
	first := cardJSON("card-a", "Hello", "heart", "10", 0, 0, 120, 80)
	second := cardJSON("card-b", "Goodbye", "star", "10", 200, 40, 160, 100)
	if mutate != nil {
		first = mutate(first, true)
		second = mutate(second, false)
	}
	return parseDuplicateDoc(t, `{"version":"1","children":[`+first+`,`+second+`]}`)
}

func TestDuplicateDetectionIgnoresInstanceContentAndRootPlacement(t *testing.T) {
	doc := twoCardDocument(t, nil)
	candidates := detectInDocs(doc)
	if len(candidates) != 1 {
		t.Fatalf("candidates = %+v", candidates)
	}
	candidate := candidates[0]
	if candidate.Count != 2 || candidate.Nodes != 4 || candidate.Files != 1 || candidate.Variant {
		t.Fatalf("candidate = %+v", candidate)
	}
	if candidate.Occurrences[0].NodeID != "card-a" || candidate.Occurrences[1].NodeID != "card-b" {
		t.Fatalf("occurrences = %+v", candidate.Occurrences)
	}
	overrides := map[string]ComponentOverride{}
	for _, override := range candidate.Overrides {
		overrides[override.Path+"/"+override.Property] = override
	}
	if got := overrides["card-a-title/content"].Values; len(got) != 2 || got[0] != "Hello" || got[1] != "Goodbye" {
		t.Fatalf("content override = %+v, all overrides %+v", got, candidate.Overrides)
	}
	if got := overrides["card-a-icon/icon"].Values; len(got) != 2 || got[0] != "heart" || got[1] != "star" {
		t.Fatalf("icon override = %+v", got)
	}
	if got := overrides["/width"].Values; len(got) != 2 || fmt.Sprint(got[0]) != "120" || fmt.Sprint(got[1]) != "160" {
		t.Fatalf("root width override = %+v", got)
	}
	for key := range overrides {
		if strings.HasSuffix(key, "/x") || strings.HasSuffix(key, "/y") || strings.HasSuffix(key, "/name") {
			t.Fatalf("placement or name recorded as an override: %s in %+v", key, candidate.Overrides)
		}
	}
}

func TestDuplicateDetectionNormalizesNumericRepresentations(t *testing.T) {
	first := cardJSON("card-a", "One", "heart", "10", 0, 0, 120, 80)
	second := cardJSON("card-b", "Two", "heart", "10.0", 200, 0, 120, 80)
	doc := parseDuplicateDoc(t, `{"version":"1","children":[`+first+`,`+second+`]}`)
	candidates := detectInDocs(doc)
	if len(candidates) != 1 || candidates[0].Variant {
		t.Fatalf("numeric forms did not exact-match: %+v", candidates)
	}
	for _, override := range candidates[0].Overrides {
		if override.Property == "padding" {
			t.Fatalf("1 and 1.0 became a variant override: %+v", override)
		}
	}
}

func replaceOnce(s, old, replacement string) string {
	return strings.Replace(s, old, replacement, 1)
}

func TestNearDuplicatePaddingIsAVariant(t *testing.T) {
	doc := twoCardDocument(t, func(card string, first bool) string {
		if first {
			return card
		}
		return replaceOnce(card, `"padding":10`, `"padding":12`)
	})
	candidates := detectInDocs(doc)
	if len(candidates) != 1 || !candidates[0].Variant {
		t.Fatalf("candidates = %+v", candidates)
	}
	var padding *ComponentOverride
	for i := range candidates[0].Overrides {
		if candidates[0].Overrides[i].Property == "padding" {
			padding = &candidates[0].Overrides[i]
		}
	}
	if padding == nil || len(padding.Values) != 2 {
		t.Fatalf("padding override missing: %+v", candidates[0].Overrides)
	}
}

func TestLargeNumericDifferenceIsNotAVariant(t *testing.T) {
	doc := twoCardDocument(t, func(card string, first bool) string {
		if first {
			return card
		}
		return replaceOnce(card, `"padding":10`, `"padding":100`)
	})
	if candidates := detectInDocs(doc); len(candidates) != 0 {
		t.Fatalf("large padding difference reported as a near-duplicate: %+v", candidates)
	}
}

func TestVariantNumericToleranceDoesNotMergeDistantExactGroups(t *testing.T) {
	cards := make([]string, 0, 6)
	for _, padding := range []string{"0", "1", "100"} {
		for replica := range 2 {
			id := fmt.Sprintf("card-%s-%d", padding, replica)
			cards = append(cards, cardJSON(id, "Same", "heart", padding, replica*150, 0, 120, 80))
		}
	}
	doc := parseDuplicateDoc(t, `{"version":"1","children":[`+strings.Join(cards, ",")+`]}`)
	candidates := detectInDocs(doc)
	if len(candidates) != 2 {
		t.Fatalf("candidates = %+v", candidates)
	}
	for _, candidate := range candidates {
		if candidate.Count == 6 {
			t.Fatalf("distant padding values merged into one variant: %+v", candidates)
		}
	}
}

func TestDifferentDescendantPositionIsNotAnExactMatch(t *testing.T) {
	doc := twoCardDocument(t, func(card string, first bool) string {
		if first {
			return card
		}
		return replaceOnce(card, `"x":4,"y":5`, `"x":6,"y":5`)
	})
	candidates := detectInDocs(doc)
	if len(candidates) != 1 || !candidates[0].Variant {
		t.Fatalf("position-only difference = %+v", candidates)
	}
}

func TestManyPropertyDifferencesAreNotAVariant(t *testing.T) {
	doc := twoCardDocument(t, func(card string, first bool) string {
		if first {
			return card
		}
		updated := replaceOnce(card, `"padding":10`, `"padding":12`)
		updated = replaceOnce(updated, `"fontSize":16`, `"fontSize":18`)
		updated = replaceOnce(updated, `"x":4,"y":5`, `"x":6,"y":5`)
		updated = replaceOnce(updated, `"fontSize":12`, `"fontSize":13`)
		return updated
	})
	if candidates := detectInDocs(doc); len(candidates) != 0 {
		t.Fatalf("too-different copies reported: %+v", candidates)
	}
}

func TestDifferentRefTargetsAndStructureAreNotVariants(t *testing.T) {
	base := func(id, target string, swapped bool) string {
		children := `{"id":"` + id + `-inst","type":"ref","ref":"` + target + `"},{"id":"` + id + `-a","type":"text","content":"A"},{"id":"` + id + `-b","type":"text","content":"B"}`
		if swapped {
			children = `{"id":"` + id + `-a","type":"text","content":"A"},{"id":"` + id + `-inst","type":"ref","ref":"` + target + `"},{"id":"` + id + `-b","type":"text","content":"B"}`
		}
		return `{"id":"` + id + `","type":"frame","layout":"vertical","children":[` + children + `]}`
	}
	components := `{"id":"one","type":"frame","reusable":true,"children":[{"id":"one-label","type":"text"}]},{"id":"two","type":"frame","reusable":true,"children":[{"id":"two-label","type":"text"}]}`
	for name, second := range map[string]string{
		"different ref target":  base("copy-b", "two", false),
		"different child order": base("copy-b", "one", true),
	} {
		t.Run(name, func(t *testing.T) {
			doc := parseDuplicateDoc(t, `{"version":"1","children":[`+components+`,`+base("copy-a", "one", false)+`,`+second+`]}`)
			if candidates := detectInDocs(doc); len(candidates) != 0 {
				t.Fatalf("structural difference reported: %+v", candidates)
			}
		})
	}
}

func TestSmallSectionAndReusableSubtreesAreNotCandidates(t *testing.T) {
	doc := parseDuplicateDoc(t, `{"version":"1","children":[
		{"id":"small-a","type":"frame","children":[{"id":"sa-t","type":"text"},{"id":"sa-u","type":"text"}]},
		{"id":"small-b","type":"frame","children":[{"id":"sb-t","type":"text"},{"id":"sb-u","type":"text"}]},
		{"id":"comp-a","type":"frame","reusable":true,"children":[{"id":"ca-t","type":"text"},{"id":"ca-u","type":"text"},{"id":"ca-v","type":"text"}]},
		{"id":"comp-b","type":"frame","reusable":true,"children":[{"id":"cb-t","type":"text"},{"id":"cb-u","type":"text"},{"id":"cb-v","type":"text"}]},
		{"id":"section-a","type":"section"},{"id":"section-b","type":"section"}]}`)
	if candidates := detectInDocs(doc); len(candidates) != 0 {
		t.Fatalf("excluded or small subtrees reported: %+v", candidates)
	}
}

func innerGroupJSON(id string) string {
	return `{"id":"` + id + `","type":"frame","padding":8,"layout":"vertical","children":[
		{"id":"` + id + `-a","type":"text","content":"A","x":0,"y":0},
		{"id":"` + id + `-b","type":"text","content":"B","x":0,"y":20},
		{"id":"` + id + `-c","type":"text","content":"C","x":0,"y":40}]}`
}

func outerJSON(id, inner string) string {
	return `{"id":"` + id + `","type":"frame","fill":"#fff","children":[` + innerGroupJSON(inner) + `,{"id":"` + id + `-tail","type":"text","content":"tail","x":0,"y":80}]}`
}

func TestNestedRepeatedPartsAreSuppressedAndIndependentCopiesRecounted(t *testing.T) {
	nestedOnly := parseDuplicateDoc(t, `{"version":"1","children":[`+outerJSON("outer-a", "inner-a")+`,`+outerJSON("outer-b", "inner-b")+`]}`)
	candidates := detectInDocs(nestedOnly)
	if len(candidates) != 1 || candidates[0].Nodes != 6 {
		t.Fatalf("nested-only candidates = %+v", candidates)
	}

	withIndependent := parseDuplicateDoc(t, `{"version":"1","children":[`+outerJSON("outer-a", "inner-a")+`,`+outerJSON("outer-b", "inner-b")+`,`+innerGroupJSON("inner-c")+`,`+innerGroupJSON("inner-d")+`]}`)
	candidates = detectInDocs(withIndependent)
	if len(candidates) != 2 {
		t.Fatalf("independent copies candidates = %+v", candidates)
	}
	var inner *ComponentCandidate
	for i := range candidates {
		if candidates[i].Nodes == 4 {
			inner = &candidates[i]
		}
	}
	if inner == nil || inner.Count != 2 || inner.Occurrences[0].NodeID != "inner-c" || inner.Occurrences[1].NodeID != "inner-d" {
		t.Fatalf("inner candidate = %+v, all %+v", inner, candidates)
	}
}

func TestNestedDescendantOverridesAreExtracted(t *testing.T) {
	component := `{"id":"button","type":"frame","reusable":true,"children":[{"id":"label","type":"text","content":"Button"}]}`
	instance := func(id, text string, hasOverride bool) string {
		descendants := "null"
		if hasOverride {
			descendants = `{"label":{"content":"` + text + `"}}`
		}
		return `{"id":"` + id + `","type":"frame","padding":8,"children":[
			{"id":"` + id + `-action","type":"ref","ref":"button","descendants":` + descendants + `},
			{"id":"` + id + `-a","type":"text","content":"A"},
			{"id":"` + id + `-b","type":"text","content":"B"}]}`
	}
	doc := parseDuplicateDoc(t, `{"version":"1","children":[`+component+`,`+instance("copy-a", "Open", true)+`,`+instance("copy-b", "", false)+`]}`)
	candidates := detectInDocs(doc)
	if len(candidates) != 1 {
		t.Fatalf("candidates = %+v", candidates)
	}
	var found *ComponentOverride
	for i := range candidates[0].Overrides {
		override := &candidates[0].Overrides[i]
		if override.Path == "copy-a-action/label" && override.Property == "content" {
			found = override
		}
	}
	if found == nil || len(found.Values) != 2 || found.Values[0] != "Open" || found.Values[1] != nil {
		t.Fatalf("nested override = %+v, all %+v", found, candidates[0].Overrides)
	}
}

func TestFirstInputSuppliesTheRepresentativeAcrossFiles(t *testing.T) {
	variant := parseDuplicateDoc(t, `{"version":"1","children":[`+replaceOnce(cardJSON("card-v", "Variant", "heart", "12", 0, 0, 120, 80), `"padding":12`, `"padding":12`)+`]}`)
	exact := parseDuplicateDoc(t, `{"version":"1","children":[`+cardJSON("card-a", "A", "heart", "10", 0, 0, 120, 80)+`,`+cardJSON("card-b", "B", "heart", "10", 200, 0, 120, 80)+`]}`)
	candidates := detectInDocs(variant, exact)
	if len(candidates) != 1 || !candidates[0].Variant || candidates[0].Files != 2 {
		t.Fatalf("candidates = %+v", candidates)
	}
	if candidates[0].Occurrences[0].FilePath != "a.ble" || candidates[0].Occurrences[0].NodeID != "card-v" {
		t.Fatalf("representative occurrence = %+v", candidates[0].Occurrences[0])
	}
}

func BenchmarkSubtreeIndex(b *testing.B) {
	for _, kind := range benchKinds {
		b.Run(kind.name, func(b *testing.B) {
			src := newBenchSource(b, kind.generate)
			doc := src.parse(b)
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				NewSubtreeIndex(doc)
			}
			b.StopTimer()
			b.ReportMetric(float64(doc.NodeCount()), "nodes")
		})
	}
}

func BenchmarkDetectComponentCandidates(b *testing.B) {
	for _, kind := range benchKinds {
		b.Run(kind.name, func(b *testing.B) {
			src := newBenchSource(b, kind.generate)
			doc := src.parse(b)
			input := []SubtreeIndexInput{{FilePath: src.dir, Index: NewSubtreeIndex(doc)}}
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				DetectComponentCandidates(input)
			}
			b.StopTimer()
			b.ReportMetric(float64(doc.NodeCount()), "nodes")
		})
	}
}
