package editor

// agent_skills.go lets a person pick a skill for one Agent request: a bundled
// skill, the project's .blueline/SKILL.md, or a SKILL.md they added. Added skills
// stay where they are and are read when a request is sent.

import (
	"blueline/internal/projects"
	"blueline/internal/toolhost"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/auron-labs/mygo"
)

type skillKind int

const (
	bundledSkill skillKind = iota
	projectSkill
	addedSkill
)

// agentSkill is a skill the composer can attach to a request. path is the
// read_skill path of a bundled skill and the SKILL.md file of an added one.
type agentSkill struct {
	name string
	kind skillKind
	path string
}

// tag says where a skill of this kind comes from.
func (k skillKind) tag() string {
	switch k {
	case bundledSkill:
		return "Bundled"
	case projectSkill:
		return "Project"
	case addedSkill:
		return "Added"
	}
	return ""
}

// pickableBundledSkills are the bundled skills worth choosing for a request;
// every agent turn reads the skill index and the reference files its task needs.
var pickableBundledSkills = []agentSkill{
	designSystemSkill,
	implementSkill,
}

// designSystemSkill is what the design system picker's "New system from code…"
// chooses, with systemFromCodePrompt as the request.
var designSystemSkill = agentSkill{name: "Design system from code", kind: bundledSkill, path: "design-system-from-code.md"}

const systemFromCodePrompt = "Build a design system from code"

// implementSkill is what the Implementation tab's Reconcile chooses.
var implementSkill = agentSkill{name: "Implement design", kind: bundledSkill, path: "implement.md"}

func (s agentSkill) id() string { return fmt.Sprintf("%d:%s", s.kind, s.path) }

// availableSkills lists the skills matching filter: bundled, the active
// project's, then the ones the person added.
func (a *editorApp) availableSkills(filter string) []agentSkill {
	skills := slices.Clone(pickableBundledSkills)
	if project := a.activeProject(); project != nil && a.panel().guidedProject == project.Path {
		skills = append(skills, agentSkill{name: "Project guidance", kind: projectSkill})
	}
	for _, file := range a.cv.sh.prefs.Skills {
		skills = append(skills, agentSkill{name: filepath.Base(filepath.Dir(file)), kind: addedSkill, path: file})
	}
	return slices.DeleteFunc(skills, func(s agentSkill) bool { return !matchesQuery(s.name, filter) })
}

// findProjectGuidance looks, in the background, for guidance of the active
// project's own for the menu to list.
func (a *editorApp) findProjectGuidance(post func(func())) {
	active := a.activeProject()
	if active == nil {
		return
	}
	p, project := a.panel(), *active
	inBackground(post, "editorApp.findProjectGuidance", func() func() {
		found := toolhost.HasProjectSkill(project)
		return func() {
			switch {
			case found:
				p.guidedProject = project.Path
			case p.guidedProject == project.Path:
				p.guidedProject = ""
			}
		}
	})
}

// skillInstructions reads the skill's instructions for one request to the
// project's agent, fresh from disk for project and added skills.
func skillInstructions(project *projects.Project, s agentSkill) (string, error) {
	switch s.kind { //nolint:exhaustive // the remaining kinds return an error below
	case bundledSkill:
		return toolhost.ReadSkill(s.path), nil
	case projectSkill:
		if project == nil {
			return "", errors.New("this design is not in a project, so there is no project guidance")
		}
		text, err := toolhost.ProjectGuidance(*project)
		if err != nil {
			return "", fmt.Errorf("the project guidance could not be read: %w. Remove it from this request or restore .blueline/SKILL.md", err)
		}
		return text, nil
	}
	text, err := toolhost.ReadSkillFile(s.path)
	if err != nil {
		return "", fmt.Errorf("the skill %q could not be read from %s: %w. Restore the file, or remove the skill from the menu", s.name, s.path, err)
	}
	return text, nil
}

// chosenSkill is the skill for one request as the prompt carries it.
func chosenSkill(project *projects.Project, s agentSkill) (toolhost.Skill, error) {
	text, err := skillInstructions(project, s)
	if err != nil {
		return toolhost.Skill{}, err
	}
	return toolhost.Skill{Name: s.name, Text: text, Added: s.kind == addedSkill}, nil
}

// resolveSkillFile returns the SKILL.md a person chose: the file itself or the
// one inside the chosen folder.
func resolveSkillFile(chosen string) (string, error) {
	info, err := os.Stat(chosen)
	if err != nil {
		return "", fmt.Errorf("stat skill path: %w", err)
	}
	if info.IsDir() {
		chosen = filepath.Join(chosen, "SKILL.md")
		if info, err = os.Stat(chosen); err != nil {
			return "", fmt.Errorf("%s has no SKILL.md", filepath.Base(filepath.Dir(chosen)))
		}
	}
	if filepath.Base(chosen) != "SKILL.md" || !info.Mode().IsRegular() {
		return "", errors.New("choose a SKILL.md file, or a folder that contains one")
	}
	abs, err := filepath.Abs(chosen)
	if err != nil {
		return "", fmt.Errorf("resolve skill path: %w", err)
	}
	return abs, nil
}

// addSkill lists the skill file, from resolveSkillFile, in the menu.
func (p *prefs) addSkill(file string) agentSkill {
	if !slices.Contains(p.Skills, file) {
		p.Skills = append(p.Skills, file)
		p.save()
	}
	return agentSkill{name: filepath.Base(filepath.Dir(file)), kind: addedSkill, path: file}
}

func (a *editorApp) removeSkill(s agentSkill) {
	prefs := a.cv.sh.prefs
	prefs.Skills = slices.DeleteFunc(prefs.Skills, func(file string) bool { return file == s.path })
	prefs.save()
	if p := a.panel(); p.skill != nil && *p.skill == s {
		p.skill = nil
	}
	a.panel().skillHover, a.panel().focusPrompt = "", true
}

// chooseSkill attaches the skill to the next request. A typed "/query" is
// consumed.
func (p *agentPanel) chooseSkill(s agentSkill) {
	if _, slash := p.slashQuery(); slash {
		p.prompt = ""
	}
	p.skill, p.skillMenu, p.focusPrompt = &s, false, true
}

func (a *editorApp) addSkillDialog(folder bool) {
	win := a.win
	if win == nil {
		return
	}
	options := mygo.OpenDialogOptions{Parent: win, Title: "Add SKILL.md file", Directory: folder}
	if folder {
		options.Title = "Add skill folder"
	} else {
		options.Filters = []mygo.FileFilter{{Name: "Skills", Extensions: []string{"md"}}}
	}
	inBackground(onWindow(win), "editorApp.addSkillDialog", func() func() {
		paths, err := mygo.Dialog.Open(options)
		if err == nil && len(paths) == 0 {
			return nil
		}
		file := ""
		if err == nil {
			file, err = resolveSkillFile(paths[0])
		}
		return func() {
			p := a.panel()
			switch {
			case p.closed:
			case err != nil:
				p.notice = err.Error()
			default:
				p.chooseSkill(a.cv.sh.prefs.addSkill(file))
				p.notice = ""
			}
		}
	})
}
