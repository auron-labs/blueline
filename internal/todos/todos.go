// Package todos keeps a project's to do list: tasks the person and agents add
// and tick off. The list lives in the project's .blueline/todos.json, next to
// the designs, so it is committed with them.
package todos

import (
	"blueline/internal/appdata"
	"blueline/internal/projects"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

const (
	fileName    = "todos.json"
	fileVersion = 1
)

// File is the project's todos.json.
type File struct {
	Version int    `json:"version"`
	Tasks   []Task `json:"tasks"`
}

// Task is one to do. Location says where it applies, for example
// "Home · Hero".
type Task struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Location string `json:"location,omitempty"`
	Done     bool   `json:"done"`
}

// Change is an update to a task; a nil field is left as it is.
type Change struct {
	Title    *string
	Location *string
	Done     *bool
}

// Path is the file of the project at root.
func Path(root string) string { return filepath.Join(projects.DesignDir(root), fileName) }

// Load reads the project's list. A project without a file has no tasks.
func Load(root string) (File, error) {
	data, err := os.ReadFile(filepath.Clean(Path(root)))
	if errors.Is(err, os.ErrNotExist) {
		return File{Version: fileVersion, Tasks: []Task{}}, nil
	}
	if err != nil {
		return File{}, fmt.Errorf("read %s: %w", Path(root), err)
	}
	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		return File{}, fmt.Errorf("%s: %w", Path(root), err)
	}
	if f.Version != fileVersion {
		return File{}, fmt.Errorf("%s: unsupported version %d (supported: %d)", Path(root), f.Version, fileVersion)
	}
	if f.Tasks == nil {
		f.Tasks = []Task{}
	}
	return f, nil
}

// Counts returns how many tasks are open and how many are done.
func (f File) Counts() (open, done int) {
	for _, t := range f.Tasks {
		if t.Done {
			done++
		} else {
			open++
		}
	}
	return open, done
}

// mu serialises changes, which read the file, edit it and write it back.
var mu sync.Mutex

func modify(root string, edit func(*File) (Task, error)) (Task, error) {
	mu.Lock()
	defer mu.Unlock()
	f, err := Load(root)
	if err != nil {
		return Task{}, err
	}
	task, err := edit(&f)
	if err != nil {
		return Task{}, err
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return Task{}, fmt.Errorf("encode %s: %w", fileName, err)
	}
	if err := os.MkdirAll(projects.DesignDir(root), 0o750); err != nil {
		return Task{}, fmt.Errorf("create %s: %w", projects.DesignDir(root), err)
	}
	return task, appdata.WriteFileAtomic(Path(root), append(data, '\n'), 0o644)
}

func (f File) index(id string) (int, error) {
	for i, t := range f.Tasks {
		if t.ID == id {
			return i, nil
		}
	}
	return 0, fmt.Errorf("no task %q", id)
}

// nextID is "t" and a number above every number in use.
func (f File) nextID() string {
	highest := 0
	for _, t := range f.Tasks {
		if n, err := strconv.Atoi(strings.TrimPrefix(t.ID, "t")); err == nil {
			highest = max(highest, n)
		}
	}
	return "t" + strconv.Itoa(highest+1)
}

func cleanTitle(title string) (string, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return "", errors.New("a task needs a title")
	}
	return title, nil
}

// Add appends an open task.
func Add(root, title, location string) (Task, error) {
	title, err := cleanTitle(title)
	if err != nil {
		return Task{}, err
	}
	return modify(root, func(f *File) (Task, error) {
		task := Task{ID: f.nextID(), Title: title, Location: strings.TrimSpace(location)}
		f.Tasks = append(f.Tasks, task)
		return task, nil
	})
}

// Update changes a task and returns it as it is now.
func Update(root, id string, change Change) (Task, error) {
	return modify(root, func(f *File) (Task, error) {
		i, err := f.index(id)
		if err != nil {
			return Task{}, err
		}
		task := &f.Tasks[i]
		if change.Title != nil {
			if task.Title, err = cleanTitle(*change.Title); err != nil {
				return Task{}, err
			}
		}
		if change.Location != nil {
			task.Location = strings.TrimSpace(*change.Location)
		}
		if change.Done != nil {
			task.Done = *change.Done
		}
		return *task, nil
	})
}

// Remove deletes a task and returns it.
func Remove(root, id string) (Task, error) {
	return modify(root, func(f *File) (Task, error) {
		i, err := f.index(id)
		if err != nil {
			return Task{}, err
		}
		task := f.Tasks[i]
		f.Tasks = append(f.Tasks[:i], f.Tasks[i+1:]...)
		return task, nil
	})
}
