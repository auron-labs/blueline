package ble

import (
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// tasteFindings lays out a document whose top level is the given layers and
// returns its taste findings.
func tasteFindings(t *testing.T, layers string) []BindingFinding {
	t.Helper()
	d, err := Parse(strings.NewReader(`{"version":"1","children":[`+layers+`]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	laid := d.Layout(nil)
	findings := make([]BindingFinding, 0, len(laid.Roots))
	for _, root := range laid.Roots {
		findings = append(findings, laid.LayerTaste(root)...)
	}
	return findings
}

// page wraps children in a plain top-level screen.
func page(children ...string) string {
	return `{"id":"page","type":"frame","layout":"none","x":0,"y":0,"width":400,"height":800,"fill":"#FFFFFF","children":[` + strings.Join(children, ",") + `]}`
}

func card(id, extra string, children ...string) string {
	return `{"id":"` + id + `","type":"frame","layout":"none","x":16,"y":16,"width":360,"height":240,"cornerRadius":12,"fill":"#F2F4F7"` + extra + `,"children":[` + strings.Join(children, ",") + `]}`
}

func text(id, extra string) string {
	return `{"id":"` + id + `","type":"text","x":24,"y":24,"content":"Invoices","fontFamily":"Hanken Grotesk","fill":"#111111"` + extra + `}`
}

func TestLayerTasteKinds(t *testing.T) {
	shadow := func(blur int) string {
		return fmt.Sprintf(`,"effect":{"type":"shadow","shadowType":"outer","offset":{"x":0,"y":4},"blur":%d,"color":"#00000033"}`, blur)
	}
	sizes := func(sizes ...string) string {
		texts := make([]string, 0, len(sizes))
		for i, s := range sizes {
			texts = append(texts, text("t"+s, fmt.Sprintf(`,"y":%d,"fontSize":%s`, i*40, s)))
		}
		return page(texts...)
	}
	cases := []struct {
		kind, yes, no string
	}{
		{FindingDefaultFont, page(text("t", `,"fontFamily":"Inter"`)), page(text("t", ""))},
		{FindingStockAccent, page(`{"id":"r","type":"rectangle","width":40,"height":40,"fill":"#6366F1"}`), page(`{"id":"r","type":"rectangle","width":40,"height":40,"fill":"#E11D48"}`)},
		{FindingStockAccent, page(`{"id":"r","type":"rectangle","width":40,"height":40,"fill":"#7C3AED"}`), page(`{"id":"r","type":"rectangle","width":40,"height":40,"fill":"#1D4ED8"}`)},
		{
			FindingWarmDefault,
			`{"id":"page","type":"frame","width":400,"height":800,"fill":"#F7F1E8","children":[{"id":"b","type":"rectangle","width":120,"height":40,"fill":"#C0532D"}]}`,
			`{"id":"page","type":"frame","width":400,"height":800,"fill":"#FFFFFF","children":[{"id":"b","type":"rectangle","width":120,"height":40,"fill":"#C0532D"}]}`,
		},
		{FindingBorderAndShadow, page(card("c", `,"stroke":"#D0D5DD","strokeWidth":1`+shadow(8))), page(card("c", shadow(8)))},
		{
			FindingNestedCards,
			page(card("outer", "", `{"id":"inner","type":"frame","x":16,"y":16,"width":320,"height":120,"cornerRadius":8,"fill":"#FFFFFF"}`)),
			page(card("outer", "", `{"id":"button","type":"frame","x":16,"y":16,"width":120,"height":40,"cornerRadius":8,"fill":"#1D4ED8"}`)),
		},
		{FindingHeavyShadow, page(card("c", shadow(48))), page(card("c", shadow(12)))},
		{
			FindingSideStripe,
			page(card("c", `,"stroke":"#1D4ED8","strokeWidth":{"left":4}`)),
			page(card("c", `,"stroke":"#1D4ED8","strokeWidth":{"left":4,"top":1}`)),
		},
		{
			FindingGradientText,
			page(text("t", `,"fill":{"type":"gradient","gradientType":"linear","colors":[{"color":"#7C3AED","position":0},{"color":"#2563EB","position":1}]}`)),
			page(text("t", "")),
		},
		{FindingEmojiIcon, page(text("t", `,"content":"🍕"`)), page(text("t", `,"content":"Pizza 🍕"`))},
		{FindingEmojiIcon, page(`{"id":"i","type":"icon","library":"twemoji","icon":"pizza","width":24,"height":24}`), page(`{"id":"i","type":"icon","library":"lucide","icon":"pizza","width":24,"height":24}`)},
		{FindingTrackedCaps, page(text("t", `,"content":"NEW","fontSize":11,"letterSpacing":1`)), page(text("t", `,"content":"NEW","fontSize":11`))},
		{FindingTypeSizes, sizes("11", "12", "13", "14", "16", "20", "28"), sizes("12", "14", "20", "28")},
		{FindingFlatType, sizes("14", "16"), sizes("14", "24")},
		{FindingTextAtEdge, page(card("c", "", text("t", `,"x":4,"y":40`))), page(card("c", "", text("t", `,"x":16,"y":40`)))},
		{FindingPlaceholderCopy, page(text("t", `,"content":"Lorem ipsum dolor"`)), page(text("t", `,"content":"Soup of the day"`))},
		{FindingCopyTell, page(text("t", `,"content":"A seamless way to pay"`)), page(text("t", `,"content":"Pay your invoices"`))},
		{
			FindingEmptyPicture,
			page(`{"id":"p","type":"rectangle","width":360,"height":200,"fill":"#E4E7EC","blueline":{"picture":"tinned tomatoes on a tiled counter"}}`),
			page(`{"id":"p","type":"rectangle","width":360,"height":200,"fill":[{"type":"image","url":"./tomatoes.png","mode":"cover"}],"blueline":{"picture":"tinned tomatoes on a tiled counter"}}`),
		},
	}
	for _, tc := range cases {
		t.Run(tc.kind, func(t *testing.T) {
			has := func(findings []BindingFinding) bool {
				return slices.ContainsFunc(findings, func(f BindingFinding) bool { return f.Kind == tc.kind })
			}
			if yes := tasteFindings(t, tc.yes); !has(yes) {
				t.Errorf("not reported in %s\ngot %+v", tc.yes, yes)
			} else if i := slices.IndexFunc(yes, func(f BindingFinding) bool { return f.Kind == tc.kind }); yes[i].Advisory == (tc.kind == FindingPlaceholderCopy) {
				t.Errorf("%s advisory = %v", tc.kind, yes[i].Advisory)
			}
			if no := tasteFindings(t, tc.no); has(no) {
				t.Errorf("reported in %s\ngot %+v", tc.no, no)
			}
		})
	}
}

func TestLayerTasteReportsInstanceInternalsAtTheComponent(t *testing.T) {
	findings := tasteFindings(t, `{"id":"badge","type":"frame","reusable":true,"width":80,"height":24,"children":[
			{"id":"badge-label","type":"text","content":"NEW","fontFamily":"Hanken Grotesk","fontSize":11,"letterSpacing":1}]},
		{"id":"page","type":"frame","x":200,"y":0,"width":400,"height":400,"fill":"#FFFFFF","children":[
			{"id":"a","type":"ref","ref":"badge"},{"id":"b","type":"ref","ref":"badge","y":40}]}`)
	var at []string
	for _, f := range findings {
		if f.Kind == FindingTrackedCaps {
			at = append(at, f.NodeID)
		}
	}
	if !slices.Equal(at, []string{"badge-label"}) {
		t.Fatalf("tracked-caps reported at %v, want only the component's label", at)
	}
}

// The word lists mirror lists in the skill files agents read.
func TestTasteListsMatchTheSkills(t *testing.T) {
	read := func(name string) string {
		raw, err := fs.ReadFile(os.DirFS("../toolhost/skills"), name)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	split := func(text string) []string {
		var items []string
		for _, item := range regexp.MustCompile(`[,;]`).Split(text, -1) {
			item = strings.Trim(strings.TrimSpace(item), `".`)
			item = strings.TrimPrefix(item, "and for display ")
			item = strings.TrimSuffix(item, " in italics")
			if item != "" {
				items = append(items, item)
			}
		}
		slices.Sort(items)
		return items
	}
	sorted := func(s []string) []string { s = slices.Clone(s); slices.Sort(s); return s }

	reflex := regexp.MustCompile(`These mean you stopped looking\.\*\* As a default: (.*?)\. Use one`).FindStringSubmatch(read("direction.md"))
	if reflex == nil {
		t.Fatal("direction.md has no reflex list")
	}
	if got, want := sorted(reflexFonts), split(reflex[1]); !slices.Equal(got, want) {
		t.Errorf("reflexFonts = %v\ndirection.md lists %v", got, want)
	}

	section := regexp.MustCompile(`(?s)## Words that give it away\n\nCut these or say the plain thing:\n\n- (.*?)\n- (.*?)\n`).FindStringSubmatch(read("copy.md"))
	if section == nil {
		t.Fatal("copy.md has no list of words that give it away")
	}
	if got, want := sorted(copyTells), split(section[1]+","+section[2]); !slices.Equal(got, want) {
		t.Errorf("copyTells = %v\ncopy.md lists %v", got, want)
	}
}
