package toolhost

// project_prompt.go keeps a project's additional prompt: `.blueline/PROMPT.md`
// is sent with every request the agent gets for that project.

import (
	"blueline/internal/projects"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ProjectPromptLimit is the most a project's additional prompt may hold, in
// bytes. It rides on every turn, so it stays small.
const ProjectPromptLimit = 8 << 10

func projectPromptFile(project projects.Project) string {
	return filepath.Join(projects.DesignDir(project.Path), "PROMPT.md")
}

func errProjectPromptTooLong(size int) error {
	return fmt.Errorf("The additional prompt is %d KiB; it can be at most %d KiB.", (size+1023)>>10, ProjectPromptLimit>>10) //nolint:revive,staticcheck // shown as is where the user edits it
}

// ProjectPrompt is the project's additional prompt, trimmed; empty when it has
// none. It fails when the file is over ProjectPromptLimit.
func ProjectPrompt(project projects.Project) (string, error) {
	data, err := os.ReadFile(projectPromptFile(project))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read project prompt: %w", err)
	}
	if len(data) > ProjectPromptLimit {
		return "", errProjectPromptTooLong(len(data))
	}
	return strings.TrimSpace(string(data)), nil
}

// SetProjectPrompt saves the project's additional prompt, or removes the file
// when text is blank.
func SetProjectPrompt(project projects.Project, text string) error {
	path := projectPromptFile(project)
	text = strings.TrimSpace(text)
	if text == "" {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove project prompt: %w", err)
		}
		return nil
	}
	if len(text) > ProjectPromptLimit {
		return errProjectPromptTooLong(len(text))
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // a project folder is as readable as its designs
		return fmt.Errorf("save project prompt: %w", err)
	}
	if err := os.WriteFile(path, []byte(text+"\n"), 0o644); err != nil { //nolint:gosec // as the designs beside it
		return fmt.Errorf("save project prompt: %w", err)
	}
	return nil
}
