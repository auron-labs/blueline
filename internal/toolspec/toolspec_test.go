package toolspec

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The Tools table in docs/agent.md is the reference people integrating an
// agent read, so it lists exactly the tools agents are offered.
func TestAgentDocListsEveryTool(t *testing.T) {
	doc, err := os.ReadFile("../../docs/agent.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(doc), "\n## Tools\n")
	if !ok {
		t.Fatal("docs/agent.md has no Tools section")
	}
	section, _, _ = strings.Cut(section, "\n## ")
	row := regexp.MustCompile("(?m)^\\| `([a-z_]+)")
	documented := map[string]bool{}
	for _, m := range row.FindAllStringSubmatch(section, -1) {
		documented[m[1]] = true
	}
	for _, tool := range Tools() {
		if !documented[tool.Name] {
			t.Errorf("docs/agent.md does not list %s", tool.Name)
		}
		delete(documented, tool.Name)
	}
	for name := range documented {
		t.Errorf("docs/agent.md lists %s, which mcp_tools.json does not define", name)
	}
}
