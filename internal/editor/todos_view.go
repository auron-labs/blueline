package editor

// todos_view.go is the inspector's To Dos tab: the project's to do list, which
// agents also read and change through their task tools.

import (
	"blueline/internal/todos"
	"fmt"
	"strings"

	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo/ui"
)

// todosState is the list as last read from the project's file. The file is read
// again when its size or time changes, so tasks an agent adds appear without a
// refresh.
type todosState struct {
	root   string
	stamp  fileStamp
	file   todos.File
	err    error
	adding bool
	draft  string
}

func (st *todosState) refresh(root string) {
	stamp := statFile(todos.Path(root))
	if st.root == root && st.stamp == stamp {
		return
	}
	st.root, st.stamp = root, stamp
	st.file, st.err = todos.Load(root)
}

// taskLocation is where a task added here applies: the open design and the
// selected layer.
func (a *editorApp) taskLocation() string {
	parts := []string{strings.TrimSuffix(a.doc.State().Name, ".ble")}
	if sel := a.cv.SelectionNodes(); len(sel) == 1 {
		if node := a.cv.DocNode(sel[0]); node != nil {
			parts = append(parts, node.Label())
		}
	}
	return strings.Join(parts, " · ")
}

func (a *editorApp) todosPanel(c *ui.Context) {
	p := appPalette(c)
	project := a.activeProject()
	if project == nil {
		components.Text(c, "To dos belong to a project. Open this design from a project to keep a list.").FontSize(13).TextColor(p.muted).Wrap()
		return
	}
	st := &a.todos
	st.refresh(project.Path)
	if st.err != nil {
		components.Text(c, st.err.Error()).FontSize(13).TextColor(p.danger).Wrap()
		return
	}
	// Rereading after a change shows it at once.
	change := func(edit func() error) {
		a.showError(edit())
		st.stamp = fileStamp{}
	}
	open, done := st.file.Counts()
	ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
		components.Text(c, fmt.Sprintf("%d open · %d done", open, done)).FontSize(12).TextColor(p.muted).Grow(1)
		components.IconButton(c, lucide.Plus(), "Add to do", components.IconButtonCompact).OnClick(func() { st.adding = !st.adding })
	})
	if st.adding {
		add := func() {
			title := strings.TrimSpace(st.draft)
			if title == "" {
				return
			}
			change(func() error { _, err := todos.Add(project.Path, title, a.taskLocation()); return err })
			st.draft, st.adding = "", false
		}
		components.TextBox(c.Key("todo-new"), &st.draft, components.TextBoxOptions{}).Label("New to do").Placeholder("What needs doing?").FillWidth().AutoFocus().OnSubmit(add)
	}
	for _, task := range st.file.Tasks {
		row := ui.Row(c.Key("todo-" + task.ID)).FillWidth().Gap(8).AlignItems(ui.Center).Padding(8).Radius(6)
		if row.Hovered() {
			row.Background(p.raised)
		}
		row.Children(func() {
			icon, tint, label := lucide.Square, p.tertiary, "Mark done"
			if task.Done {
				icon, tint, label = lucide.SquareCheck, p.accent, "Mark open"
			}
			components.IconButton(c.Key("todo-done-"+task.ID), icon(), label+": "+task.Title, components.IconButtonCompact).TextColor(tint).Shrink(0).OnClick(func() {
				finished := !task.Done
				change(func() error { _, err := todos.Update(project.Path, task.ID, todos.Change{Done: &finished}); return err })
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				title := components.Text(c, task.Title).FontSize(13).Wrap()
				if task.Done {
					title.TextColor(p.muted)
				}
				if task.Location != "" {
					components.Text(c, task.Location).FontSize(12).TextColor(p.muted).SingleLine()
				}
			})
			remove := components.IconButton(c.Key("todo-remove-"+task.ID), lucide.X(), "Remove: "+task.Title, components.IconButtonCompact).TextColor(p.tertiary).Shrink(0).OnClick(func() {
				change(func() error { _, err := todos.Remove(project.Path, task.ID); return err })
			})
			if !row.Hovered() {
				remove.Opacity(0)
			}
		})
	}
}
