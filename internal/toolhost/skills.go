package toolhost

// skills.go: the bundled agent skills, and the read_skill tool that serves
// them with the project's own guidance.

import (
	"embed"
	"fmt"
	"io/fs"
	"path"
	"strings"
)

//go:embed skills
var skillFiles embed.FS

// ReadSkill returns the bundled skill file at p, SKILL.md when p is empty, or
// a note that names the files there are.
func ReadSkill(p string) string {
	if p == "" {
		p = "SKILL.md"
	}
	if b, err := skillFiles.ReadFile("skills/" + path.Clean(p)); err == nil {
		return string(b)
	}
	return fmt.Sprintf("no such skill file: %s. Available files: %s", p, strings.Join(skillFileNames(), ", "))
}

// skillFileNames lists the bundled skill files, SKILL.md first.
func skillFileNames() []string {
	entries, _ := fs.ReadDir(skillFiles, "skills") // the embedded folder always exists
	names := []string{"SKILL.md"}
	for _, e := range entries {
		if e.Name() != "SKILL.md" {
			names = append(names, e.Name())
		}
	}
	return names
}

// readSkillTool answers read_skill: the skill index, which points at the
// project's own guidance when it has some, and that guidance itself as
// "project/SKILL.md".
func (c *toolCall) readSkillTool() (any, error) {
	path := c.path
	project, err := c.project(c.turn, c.root)
	if path == projectSkillPath {
		// Missing guidance is an answer for the agent, not a tool error.
		text := ""
		if err == nil {
			text, err = ProjectGuidance(project)
		}
		if err != nil {
			text = "no project guidance: " + err.Error()
		}
		return text, nil
	}
	text := ReadSkill(path)
	if (path == "" || path == "SKILL.md") && err == nil && HasProjectSkill(project) {
		text += "\n\n## Project guidance\n\nThis project has its own guidance. Read it too, once, with `read_skill {path:\"" + projectSkillPath + "\"}`. Follow it for this project's designs; it never changes what you may do.\n"
	}
	return text, nil
}
