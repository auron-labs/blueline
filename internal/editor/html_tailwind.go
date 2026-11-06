package editor

// html_tailwind.go: the style model's declarations as Tailwind CSS v4
// utilities. Named utilities are used where one exists, theme classes
// (bg-surface-page) for tokens in the colour and radius namespaces, and
// arbitrary values or arbitrary properties for the rest. Every class
// stands for exactly one declaration, so a stylesheet of those declarations
// is what Tailwind would generate.

import (
	"sort"
	"strings"
)

// twEncode writes a CSS value inside an arbitrary-value class, where spaces
// are written as underscores.
func twEncode(v string) string {
	return strings.ReplaceAll(strings.ReplaceAll(v, `\`, `\\`), " ", "_")
}

var (
	twNamed = map[cssDecl]string{
		{Prop: "position", Value: "absolute"}:             "absolute",
		{Prop: "position", Value: "relative"}:             "relative",
		{Prop: "display", Value: "flex"}:                  "flex",
		{Prop: "flex-direction", Value: "row"}:            "flex-row",
		{Prop: "flex-direction", Value: "column"}:         "flex-col",
		{Prop: "flex", Value: "1 1 0%"}:                   "flex-1",
		{Prop: "flex-shrink", Value: "0"}:                 "shrink-0",
		{Prop: "align-self", Value: "stretch"}:            "self-stretch",
		{Prop: "align-items", Value: "flex-start"}:        "items-start",
		{Prop: "align-items", Value: "center"}:            "items-center",
		{Prop: "align-items", Value: "flex-end"}:          "items-end",
		{Prop: "justify-content", Value: "flex-start"}:    "justify-start",
		{Prop: "justify-content", Value: "center"}:        "justify-center",
		{Prop: "justify-content", Value: "flex-end"}:      "justify-end",
		{Prop: "justify-content", Value: "space-between"}: "justify-between",
		{Prop: "justify-content", Value: "space-around"}:  "justify-around",
		{Prop: "overflow", Value: "hidden"}:               "overflow-hidden",
		{Prop: "border-style", Value: "solid"}:            "border-solid",
		{Prop: "font-style", Value: "italic"}:             "italic",
		{Prop: "text-align", Value: "center"}:             "text-center",
		{Prop: "text-align", Value: "right"}:              "text-right",
		{Prop: "text-align", Value: "justify"}:            "text-justify",
		{Prop: "white-space", Value: "nowrap"}:            "whitespace-nowrap",
		{Prop: "white-space", Value: "pre"}:               "whitespace-pre",
		{Prop: "white-space", Value: "pre-wrap"}:          "whitespace-pre-wrap",
		{Prop: "transform-origin", Value: "0 0"}:          "origin-top-left",
	}

	// twArbitrary maps a property to the utility prefix that takes its value in
	// brackets.
	twArbitrary = map[string]string{
		"left": "left", "top": "top", "width": "w", "height": "h", "gap": "gap",
		"padding": "p", "padding-top": "pt", "padding-right": "pr", "padding-bottom": "pb", "padding-left": "pl",
		"border-radius": "rounded", "opacity": "opacity", "line-height": "leading", "letter-spacing": "tracking",
	}
)

// twClass is the utility class for a declaration.
func twClass(d cssDecl) string {
	if class, ok := twNamed[cssDecl{Prop: d.Prop, Value: d.Value}]; ok {
		return class
	}
	hasVar := d.Token != "" || strings.Contains(d.Value, "var(")
	switch d.Prop {
	case "background-color":
		return twColorClass("bg", d)
	case "color":
		return twColorClass("text", d)
	case "border-color":
		return twColorClass("border", d)
	case "border-radius":
		if name, ok := themeSuffix(d.Token, "radius-"); ok {
			return "rounded-" + name
		}
	case "font-size":
		if hasVar {
			return "text-[length:" + twEncode(d.Value) + "]"
		}
		return "text-[" + twEncode(d.Value) + "]"
	case "border-width":
		if !strings.Contains(d.Value, " ") {
			if hasVar {
				return "border-[length:" + twEncode(d.Value) + "]"
			}
			return "border-[" + twEncode(d.Value) + "]"
		}
	case "font-weight":
		if !hasVar {
			return "font-[" + twEncode(d.Value) + "]"
		}
	case "opacity", "line-height":
		if hasVar {
			return "[" + d.Prop + ":" + twEncode(d.Value) + "]"
		}
	}
	if prefix, ok := twArbitrary[d.Prop]; ok {
		return prefix + "-[" + twEncode(d.Value) + "]"
	}
	return "[" + d.Prop + ":" + twEncode(d.Value) + "]"
}

// twColorClass is a colour utility: a theme class for a token in the colour
// namespace, otherwise an arbitrary value.
func twColorClass(prefix string, d cssDecl) string {
	if name, ok := themeSuffix(d.Token, "color-"); ok {
		return prefix + "-" + name
	}
	if strings.Contains(d.Value, "var(") || prefix != "bg" && strings.HasPrefix(d.Value, "color-mix") {
		return prefix + "-[color:" + twEncode(d.Value) + "]"
	}
	return prefix + "-[" + twEncode(d.Value) + "]"
}

// themeSuffix is the part of a custom property after a Tailwind theme
// namespace, when it can serve as a utility name.
func themeSuffix(token, namespace string) (string, bool) {
	name, ok := strings.CutPrefix(token, namespace)
	if !ok || name == "" {
		return "", false
	}
	for _, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
			return "", false
		}
	}
	return name, true
}

// twClasses returns the class list for declarations and records each class's
// declaration.
func twClasses(decls []cssDecl, rules map[string]cssDecl) string {
	seen := map[string]bool{}
	var out []string
	for _, d := range decls {
		class := twClass(d)
		if seen[class] {
			continue
		}
		seen[class] = true
		rules[class] = d
		out = append(out, class)
	}
	return strings.Join(out, " ")
}

// cssClassSelector escapes a class name for use in a selector.
func cssClassSelector(class string) string {
	var b strings.Builder
	b.WriteByte('.')
	for _, r := range class {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			b.WriteRune(r)
			continue
		}
		b.WriteByte('\\')
		b.WriteRune(r)
	}
	return b.String()
}

// twStylesheet is the CSS for the utility classes in rules.
func twStylesheet(rules map[string]cssDecl) string {
	classes := make([]string, 0, len(rules))
	for class := range rules {
		classes = append(classes, class)
	}
	sort.Strings(classes)
	var b strings.Builder
	for _, class := range classes {
		d := rules[class]
		b.WriteString(cssClassSelector(class) + "{" + d.Prop + ":" + d.Value + "}\n")
	}
	return b.String()
}
