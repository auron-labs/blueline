package toolhost

import (
	"blueline/internal/todos"
	"testing"
)

func TestTaskToolsKeepTheProjectsList(t *testing.T) {
	h, root, _ := trackedProject(t, false)

	added := callJSON(t, h, "add_task", map[string]any{"title": "Replace hero image", "location": "Home · Hero"})
	id := added["task"].(map[string]any)["id"].(string)
	callJSON(t, h, "add_task", map[string]any{"title": "Add dark mode"})
	callJSON(t, h, "update_task", map[string]any{"id": id, "done": true})

	all := callJSON(t, h, "list_tasks", nil)
	if all["open"] != float64(1) || all["done"] != float64(1) || len(all["tasks"].([]any)) != 2 {
		t.Fatalf("list = %v", all)
	}
	open := callJSON(t, h, "list_tasks", map[string]any{"status": "open"})["tasks"].([]any)
	if len(open) != 1 || open[0].(map[string]any)["title"] != "Add dark mode" {
		t.Fatalf("open tasks = %v", open)
	}

	callJSON(t, h, "remove_task", map[string]any{"id": id})
	if file, err := todos.Load(root); err != nil || len(file.Tasks) != 1 {
		t.Fatalf("saved list = %+v, %v", file, err)
	}

	for name, args := range map[string]map[string]any{
		"add_task":    {"title": " "},
		"update_task": {"id": "t99", "done": true},
		"remove_task": {"id": ""},
		"list_tasks":  {"status": "later"},
	} {
		payload := jsonOf(t, args)
		if _, err := h.Call(name, []byte(payload)); err == nil {
			t.Errorf("%s accepted %v", name, args)
		}
	}
}
