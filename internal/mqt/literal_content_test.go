package mqt

import "testing"

func TestTextContentIsLiteralNotAVariable(t *testing.T) {
	d := parseFixture(t, "romlin.mqt")
	label := addNode(d, nil, "text", map[string]any{"content": "$type.body.family", "fill": "$romlin:color.ink"})

	if got, ok := d.EvalStr(label, "content", Theme{}); !ok || got != "$type.body.family" {
		t.Fatalf("content evaluated to %q, %v", got, ok)
	}
	if got := d.BindingErrors(d.Layout(nil).Roots); len(got) != 0 {
		t.Errorf("binding errors for literal content: %v", got)
	}
	if got := findingsFor(d.CheckBindings(), label.ID); len(got) != 0 {
		t.Errorf("check findings for literal content: %+v", got)
	}

	label.Set("content", "$romlin:color.ink")
	d.RenameQualifiedRefs("romlin", "color.ink", "color.text")
	if got, _ := d.EvalStr(label, "content", Theme{}); got != "$romlin:color.ink" {
		t.Errorf("content rewritten to %q", got)
	}
	if got := MapVariableRefs(label.Props, func(string) string { return "renamed" }).(map[string]any); got["content"] != "$romlin:color.ink" || got["fill"] != "$renamed" {
		t.Errorf("MapVariableRefs: %+v", got)
	}
}
