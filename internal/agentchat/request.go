package agentchat

import "strings"

// RequestContext is what a request carried besides what the person typed:
// the selected layers, the chosen skill and the attached files, each as the
// transcript names them. An empty field is left out.
type RequestContext struct {
	Selection, Skill, Attached string
}

// The transcript keeps a request's context as trailing lines with these labels.
const (
	selectionLine = "Selection: "
	skillLine     = "Skill: "
	attachedLine  = "Attached: "
)

// RequestText is a request as the transcript keeps it: what the person typed,
// followed by a line for each part of its context.
func RequestText(request string, context RequestContext) string {
	var text strings.Builder
	text.WriteString(request)
	for _, line := range [][2]string{{selectionLine, context.Selection}, {skillLine, context.Skill}, {attachedLine, context.Attached}} {
		if line[1] != "" {
			text.WriteString("\n" + line[0] + line[1])
		}
	}
	return text.String()
}

// TypedText is what the person typed of a request RequestText kept.
func TypedText(text string) string {
	lines := strings.Split(text, "\n")
	for len(lines) > 1 {
		last := lines[len(lines)-1]
		if !strings.HasPrefix(last, selectionLine) && !strings.HasPrefix(last, skillLine) && !strings.HasPrefix(last, attachedLine) {
			break
		}
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n")
}
