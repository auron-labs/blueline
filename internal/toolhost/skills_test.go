package toolhost

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The router names every reference file, and every reference file is named.
func TestSkillRouterNamesEveryFile(t *testing.T) {
	named := map[string]bool{}
	for _, m := range regexp.MustCompile("`([\\w-]+\\.md)`").FindAllStringSubmatch(ReadSkill(""), -1) {
		named[m[1]] = true
	}
	for name := range named {
		if strings.HasPrefix(ReadSkill(name), "no such skill file") {
			t.Errorf("the router names %s, which is not bundled", name)
		}
	}
	for _, name := range skillFileNames() {
		if name != "SKILL.md" && !named[name] {
			t.Errorf("%s is bundled but the router does not name it", name)
		}
	}
}

func TestReadSkillUnknownPathNamesTheFiles(t *testing.T) {
	got := ReadSkill("nope.md")
	if !strings.Contains(got, "no such skill file: nope.md") {
		t.Fatalf("unknown path: %q", got)
	}
	for _, name := range skillFileNames() {
		if !strings.Contains(got, name) {
			t.Errorf("the answer does not list %s: %q", name, got)
		}
	}
	if !slices.Contains(skillFileNames(), "execute.md") {
		t.Error("execute.md is not bundled")
	}
}
