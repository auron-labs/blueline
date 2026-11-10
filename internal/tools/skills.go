package tools

// skills.go: the bundled agent skills, and the read_skill tool that serves
// them with the project's own guidance.

import (
	"embed"
	"fmt"
	"path/filepath"
)

//go:embed skills
var skillFiles embed.FS

func ReadSkill(path string) string {
	if path == "" {
		path = "SKILL.md"
	}
	if b, err := skillFiles.ReadFile("skills/" + filepath.Clean(path)); err == nil {
		return string(b)
	}
	return fmt.Sprintf("no such skill file: %s", path)
}

// readSkillTool answers read_skill: the bundled skill, which points at the
// project's own guidance when it has some, and that guidance itself as
// "project/SKILL.md".
func (c *toolCall) readSkillTool() (any, error) {
	path := c.path
	project, err := c.project(c.turn)
	if path == projectSkillPath {
		if err != nil {
			return "no project guidance: " + err.Error(), nil
		}
		text, err := ProjectGuidance(project)
		if err != nil {
			return "no project guidance: " + err.Error(), nil
		}
		return text, nil
	}
	text := ReadSkill(path)
	if (path == "" || path == "SKILL.md") && err == nil && HasProjectSkill(project) {
		text += "\n\n## Project guidance\n\nThis project has its own guidance. Read it with `read_skill {path:\"" + projectSkillPath + "\"}` after this file.\n"
	}
	return text, nil
}
