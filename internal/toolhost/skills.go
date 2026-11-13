package toolhost

// skills.go: the bundled agent skills, and the read_skill tool that serves
// them with the project's own guidance.

import (
	"embed"
	"path"
)

//go:embed skills
var skillFiles embed.FS

// ReadSkill returns the bundled skill file at p, SKILL.md when p is empty, or
// a note that there is no such file.
func ReadSkill(p string) string {
	if p == "" {
		p = "SKILL.md"
	}
	if b, err := skillFiles.ReadFile("skills/" + path.Clean(p)); err == nil {
		return string(b)
	}
	return "no such skill file: " + p
}

// readSkillTool answers read_skill: the bundled skill, which points at the
// project's own guidance when it has some, and that guidance itself as
// "project/SKILL.md".
func (c *toolCall) readSkillTool() (any, error) {
	path := c.path
	project, err := c.project(c.turn)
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
		text += "\n\n## Project guidance\n\nThis project has its own guidance. Read it with `read_skill {path:\"" + projectSkillPath + "\"}` after this file.\n"
	}
	return text, nil
}
