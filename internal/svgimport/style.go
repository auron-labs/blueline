package svgimport

// style.go resolves the properties of an element: what it inherits, its
// presentation attributes, the style sheet's rules and its style attribute,
// each over the one before.

import (
	"maps"
	"slices"
	"strings"

	"github.com/tdewolff/parse/v2"
	"github.com/tdewolff/parse/v2/css"
)

// inherited are the properties children take from their parent.
var inherited = []string{
	"color", "fill", "fill-opacity", "fill-rule", "font-family", "font-size", "font-style", "font-weight",
	"letter-spacing", "marker", "marker-end", "marker-mid", "marker-start", "stroke", "stroke-dasharray",
	"stroke-linecap", "stroke-linejoin", "stroke-opacity", "stroke-width", "text-anchor", "visibility",
}

// ownOnly are the properties that apply to the element that has them.
var ownOnly = []string{
	"clip-path", "display", "filter", "mask", "mix-blend-mode", "opacity", "stop-color", "stop-opacity",
}

// maxRules bounds the style sheet, whose rules every element is matched
// against.
const maxRules = 1000

type properties map[string]string

// rule is one simple selector, a tag, .class or #id, and what it sets.
type rule struct {
	selector    string
	specificity int
	set         properties
}

// sheet reads the style rules of every <style> element, weakest first. It
// reports whether a rule was left out for a selector or an at-rule it cannot
// follow.
func sheet(root *element) (rules []rule, skipped bool) {
	var walk func(e *element)
	walk = func(e *element) {
		if e.name == "style" {
			found, left := parseRules(e.content())
			rules, skipped = append(rules, found...), skipped || left
		}
		for _, c := range e.children {
			walk(c)
		}
	}
	walk(root)
	if len(rules) > maxRules {
		rules, skipped = rules[:maxRules], true
	}
	slices.SortStableFunc(rules, func(a, b rule) int { return a.specificity - b.specificity })
	return rules, skipped
}

func parseRules(text string) (rules []rule, skipped bool) {
	p := css.NewParser(parse.NewInputString(text), false)
	var selectors []string
	var current properties
	var selector strings.Builder
	atRules := 0
	for {
		grammar, _, data := p.Next()
		switch grammar { //nolint:exhaustive // only rules and their declarations matter
		case css.ErrorGrammar:
			return rules, skipped
		case css.BeginAtRuleGrammar:
			atRules++
			skipped = true
		case css.EndAtRuleGrammar:
			atRules--
		case css.AtRuleGrammar:
			skipped = true
		case css.QualifiedRuleGrammar, css.BeginRulesetGrammar:
			selector.Reset()
			for _, v := range p.Values() {
				selector.Write(v.Data)
			}
			selectors = append(selectors, strings.TrimSpace(selector.String()))
			if grammar == css.BeginRulesetGrammar {
				current = properties{}
			}
		case css.DeclarationGrammar:
			if current != nil {
				current[strings.ToLower(string(data))] = declared(p.Values())
			}
		case css.EndRulesetGrammar:
			for _, s := range selectors {
				specificity, simple := specificityOf(s)
				if !simple || atRules > 0 {
					skipped = true
					continue
				}
				rules = append(rules, rule{selector: s, specificity: specificity, set: current})
			}
			selectors, current = nil, nil
		}
	}
}

func specificityOf(selector string) (specificity int, simple bool) {
	if selector == "" || strings.ContainsAny(selector[1:], " .#>+~:[*") {
		return 0, false
	}
	switch selector[0] {
	case '#':
		return 2, true
	case '.':
		return 1, true
	case ':', '[', '*', '>', '+', '~', '@':
		return 0, false
	}
	return 0, true
}

func declared(values []css.Token) string {
	var b strings.Builder
	for _, v := range values {
		b.Write(v.Data)
	}
	out, _, _ := strings.Cut(b.String(), "!")
	return strings.TrimSpace(out)
}

func (r rule) matches(e *element) bool {
	switch r.selector[0] {
	case '#':
		return e.attrs["id"] == r.selector[1:]
	case '.':
		return slices.Contains(strings.Fields(e.attrs["class"]), r.selector[1:])
	}
	return e.name == r.selector
}

// cascade is the properties of e under parent.
func cascade(parent properties, e *element, rules []rule) properties {
	own := properties{}
	for _, list := range [][]string{inherited, ownOnly} {
		for _, name := range list {
			if v, ok := e.attrs[name]; ok {
				own[name] = strings.TrimSpace(v)
			}
		}
	}
	for _, r := range rules {
		if r.matches(e) {
			maps.Copy(own, r.set)
		}
	}
	if style := e.attrs["style"]; style != "" {
		p := css.NewParser(parse.NewInputString(style), true)
		for {
			grammar, _, data := p.Next()
			if grammar == css.ErrorGrammar {
				break
			}
			if grammar == css.DeclarationGrammar {
				own[strings.ToLower(string(data))] = declared(p.Values())
			}
		}
	}
	out := properties{}
	for _, name := range inherited {
		if v, ok := parent[name]; ok {
			out[name] = v
		}
	}
	for name, v := range own {
		if v != "inherit" {
			out[name] = v
		} else if from, ok := parent[name]; ok {
			out[name] = from
		}
	}
	return out
}
