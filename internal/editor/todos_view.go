package editor

// todos_view.go is the inspector's To Dos tab: the project's to do list, which
// agents also read and change through their task tools.

import (
	"blueline/internal/todos"
	"fmt"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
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

// todosKey is what the panel is built around: the project and whether its
// list could be read. Edits to the list leave it alone.
type todosKey struct{ root, err string }

func (a *editorApp) todosPanel() {
	ui.DynamicOn(live(func() todosKey {
		project := a.activeProject()
		if project == nil {
			return todosKey{}
		}
		st := &a.todos
		st.refresh(project.Path)
		if st.err != nil {
			return todosKey{root: project.Path, err: st.err.Error()}
		}
		return todosKey{root: project.Path}
	}), func(k todosKey) {
		p := appPalette()
		switch {
		case k.root == "":
			components.Text("To dos belong to a project. Open this design from a project to keep a list.").Style(s.FontSize(13), s.TextColor(p.muted))
		case k.err != "":
			components.Text(k.err).Style(s.FontSize(13), s.TextColor(p.danger))
		default:
			a.todosList(k.root)
		}
	})
}

func (a *editorApp) todosList(root string) {
	p := appPalette()
	st := &a.todos
	// Rereading after a change shows it at once.
	change := func(edit func() error) {
		a.showError(edit())
		st.stamp = fileStamp{}
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
		ui.Text(live(func() string {
			st.refresh(root)
			open, done := st.file.Counts()
			return fmt.Sprintf("%d open · %d done", open, done)
		})).Style(s.FontSize(12), s.TextColor(p.muted), s.Grow(1))
		components.IconButton(lucide.Plus(), "Add to do", components.IconButtonCompact).OnClick(func() { st.adding = !st.adding })
	})
	ui.Show(live(func() bool { return st.adding }), func() {
		add := func() {
			title := strings.TrimSpace(st.draft)
			if title == "" {
				return
			}
			change(func() error { _, err := todos.Add(root, title, a.taskLocation()); return err })
			st.draft, st.adding = "", false
		}
		draft := bound(func() string { return st.draft }, func(v string) { st.draft = v })
		components.TextBox(draft, components.TextBoxOptions{}).Label("New to do").Placeholder("What needs doing?").OnSubmit(add).Style(s.Width(s.Fill)).Key("todo-new").AutoFocus()
	})
	rebuilt(func() {
		st.refresh(root)
		for _, task := range st.file.Tasks {
			ui.Row().Key("todo-"+task.ID).Group().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Padding(8), s.Radius(6), s.Hover(s.Background(p.raised))).Children(func() {
				icon, tint, label := lucide.Square, p.tertiary, "Mark done"
				if task.Done {
					icon, tint, label = lucide.SquareCheck, p.accent, "Mark open"
				}
				components.IconButton(icon(), label+": "+task.Title, components.IconButtonCompact).Key("todo-done-"+task.ID).Style(s.TextColor(tint), s.NoShrink(true)).OnClick(func() {
					finished := !task.Done
					change(func() error { _, err := todos.Update(root, task.ID, todos.Change{Done: &finished}); return err })
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					title := components.Text(task.Title).Style(s.FontSize(13))
					if task.Done {
						title.Style(s.TextColor(p.muted))
					}
					if task.Location != "" {
						components.Text(task.Location).Style(s.FontSize(12), s.TextColor(p.muted), s.SingleLine(true))
					}
				})
				components.IconButton(lucide.X(), "Remove: "+task.Title, components.IconButtonCompact).Key("todo-remove-"+task.ID).Style(s.TextColor(p.tertiary), s.NoShrink(true), s.Opacity(0), s.GroupHover(s.Opacity(1)), s.FocusVisible(s.Opacity(1))).OnClick(func() {
					change(func() error { _, err := todos.Remove(root, task.ID); return err })
				})
			})
		}
	})
}
