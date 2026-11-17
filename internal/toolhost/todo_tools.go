package toolhost

// todo_tools.go implements the tools for the project's to do list.

import (
	"blueline/internal/todos"
	"fmt"
	"slices"
)

func (c *toolCall) listTasks() (any, error) {
	const name = "list_tasks"
	p, err := decode[struct {
		Status string `json:"status"`
	}](c, invalidPayload(name))
	if err != nil {
		return nil, err
	}
	if !slices.Contains([]string{"", "open", "done"}, p.Status) {
		return nil, fmt.Errorf("%s: status must be \"open\" or \"done\"", name)
	}
	project, err := c.project(c.turn, c.root)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	file, err := todos.Load(project.Path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	open, done := file.Counts()
	tasks := []todos.Task{}
	for _, t := range file.Tasks {
		if p.Status == "" || t.Done == (p.Status == "done") {
			tasks = append(tasks, t)
		}
	}
	return map[string]any{"tasks": tasks, "open": open, "done": done}, nil
}

func (c *toolCall) addTask() (any, error) {
	const name = "add_task"
	p, err := decode[struct {
		Title    string `json:"title"`
		Location string `json:"location"`
	}](c, invalidPayload(name))
	if err != nil {
		return nil, err
	}
	project, err := c.project(c.turn, c.root)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	task, err := todos.Add(project.Path, p.Title, p.Location)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return map[string]any{"ok": true, "task": task}, nil
}

func (c *toolCall) updateTask() (any, error) {
	const name = "update_task"
	p, err := decode[struct {
		ID       string  `json:"id"`
		Title    *string `json:"title"`
		Location *string `json:"location"`
		Done     *bool   `json:"done"`
	}](c, invalidPayload(name))
	if err != nil {
		return nil, err
	}
	if p.ID == "" {
		return nil, fmt.Errorf("%s: id required", name)
	}
	project, err := c.project(c.turn, c.root)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	task, err := todos.Update(project.Path, p.ID, todos.Change{Title: p.Title, Location: p.Location, Done: p.Done})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return map[string]any{"ok": true, "task": task}, nil
}

func (c *toolCall) removeTask() (any, error) {
	const name = "remove_task"
	p, err := decode[struct {
		ID string `json:"id"`
	}](c, invalidPayload(name))
	if err != nil {
		return nil, err
	}
	if p.ID == "" {
		return nil, fmt.Errorf("%s: id required", name)
	}
	project, err := c.project(c.turn, c.root)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if _, err := todos.Remove(project.Path, p.ID); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return map[string]any{"ok": true, "id": p.ID}, nil
}
