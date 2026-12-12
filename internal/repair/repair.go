// Package repair fixes .ble files that fail to load because string values hold
// unescaped double quotes, for example `"content":"Edit route "coder""`. It
// fixes nothing else: ble.Parse stays strict, and a repair is accepted only
// when the result loads and validates.
package repair

import (
	"blueline/internal/appdata"
	"blueline/internal/ble"
	"blueline/internal/projectlock"
	"blueline/internal/projects"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// BackupTimeLayout is the timestamp in a backup's name.
const BackupTimeLayout = "20060102T150405"

// contextRunes is how much of a changed string a Span shows.
const contextRunes = 60

// lockWait is how long Apply waits for a project another session holds, and
// lockRetry how often it tries again.
const (
	lockWait  = 5 * time.Second
	lockRetry = 25 * time.Millisecond
)

// Status is the outcome for one file.
type Status string

// The Status values report what Repair did with one file.
const (
	StatusValid      Status = "valid"      // already loads; left alone
	StatusRepairable Status = "repairable" // a fix loads and validates; not written yet
	StatusRepaired   Status = "repaired"   // fixed and written
	StatusFailed     Status = "unrepairable"
)

// Span is one string value in which quotes were escaped.
type Span struct {
	Line    int
	Escaped int
	Context string // the start of the repaired string
}

// Result is what was found in, and done to, one file.
type Result struct {
	Path    string
	Status  Status
	Problem string // why the file did not load, with line and column when known
	Escaped int    // quotes escaped
	Spans   []Span
	Reason  string // why a file is unrepairable
	Backup  string // the backup written, once repaired
	Fixed   []byte // the repaired content, when repairable
}

// Escape escapes the double quotes that cannot end the string they are in. Inside
// a string a quote ends it only when the next significant character is one of
// , } ] : or the input ends; whitespace and JSONC comments are skipped to find it.
// Existing escapes are kept as they are.
func Escape(src []byte) (fixed []byte, spans []Span) {
	out := make([]byte, 0, len(src)+16)
	line := 1
	i := 0
	for i < len(src) {
		c := src[i]
		switch {
		case c == '"':
			var s []byte
			var span *Span
			s, i, line, span = scanString(src, i, line)
			out = append(out, s...)
			if span != nil {
				spans = append(spans, *span)
			}
			continue
		case c == '/' && i+1 < len(src) && (src[i+1] == '/' || src[i+1] == '*'):
			end := commentEnd(src, i)
			line += bytes.Count(src[i:end], []byte{'\n'})
			out = append(out, src[i:end]...)
			i = end
			continue
		case c == '\n':
			line++
		}
		out = append(out, c)
		i++
	}
	return out, spans
}

// scanString copies the string starting at the quote at src[start], escaping
// the quotes inside it. It returns the copy, the index after the string, the
// line there, and a span when it escaped anything.
func scanString(src []byte, start, line int) ([]byte, int, int, *Span) {
	out := []byte{'"'}
	startLine, escaped := line, 0
	i := start + 1
	for i < len(src) {
		c := src[i]
		switch {
		case c == '\\' && i+1 < len(src):
			out = append(out, c, src[i+1])
			if src[i+1] == '\n' {
				line++
			}
			i += 2
			continue
		case c == '"' && endsString(src, i+1):
			out = append(out, c)
			var span *Span
			if escaped > 0 {
				span = &Span{Line: startLine, Escaped: escaped, Context: shorten(out)}
			}
			return out, i + 1, line, span
		case c == '"':
			out = append(out, '\\', '"')
			escaped++
		default:
			if c == '\n' {
				line++
			}
			out = append(out, c)
		}
		i++
	}
	// Unterminated: leave what was read; Parse reports it.
	return out, i, line, nil
}

// endsString reports whether the text at src[i:], after whitespace and
// comments, begins with a character that may follow a string's closing quote.
func endsString(src []byte, i int) bool {
	for i < len(src) {
		switch src[i] {
		case ' ', '\t', '\r', '\n':
			i++
		case '/':
			if i+1 < len(src) && (src[i+1] == '/' || src[i+1] == '*') {
				i = commentEnd(src, i)
				continue
			}
			return false
		case ',', '}', ']', ':':
			return true
		default:
			return false
		}
	}
	return true
}

// commentEnd is the index after the comment starting at src[i].
func commentEnd(src []byte, i int) int {
	if src[i+1] == '/' {
		for i < len(src) && src[i] != '\n' {
			i++
		}
		return i
	}
	i += 2
	for i+1 < len(src) && (src[i] != '*' || src[i+1] != '/') {
		i++
	}
	return min(i+2, len(src))
}

func shorten(s []byte) string {
	text := string(s)
	if utf8.RuneCountInString(text) <= contextRunes {
		return text
	}
	return string([]rune(text)[:contextRunes]) + "..."
}

// load parses src as the design at path, the way `validate` loads a file:
// relative to its folder, with its libraries, and validated.
func load(path string, src []byte) error {
	dir, _ := filepath.Abs(filepath.Dir(path))
	_, err := ble.Parse(bytes.NewReader(src), dir)
	return err
}

// describe adds the line and column of a JSON syntax error to its message.
func describe(src []byte, err error) string {
	var syn *json.SyntaxError
	if !errors.As(err, &syn) {
		return err.Error()
	}
	text := ble.StripJSONC(src)
	off := min(int(syn.Offset), len(text))
	line := 1 + bytes.Count(text[:off], []byte{'\n'})
	col := off - (bytes.LastIndexByte(text[:off], '\n') + 1)
	return fmt.Sprintf("%v (line %d, column %d)", err, line, col)
}

// Plan checks the file at path and works out a repair without writing anything.
func Plan(path string) (*Result, error) {
	src, err := os.ReadFile(path) //nolint:gosec // G304: reads the file the repair targets
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	res := &Result{Path: path}
	loadErr := load(path, src)
	if loadErr == nil {
		res.Status = StatusValid
		return res, nil
	}
	res.Status = StatusFailed
	res.Problem = describe(src, loadErr)
	fixed, spans := Escape(src)
	for _, s := range spans {
		res.Escaped += s.Escaped
	}
	if res.Escaped == 0 {
		res.Reason = "no unescaped quotes found; this is not the problem repair fixes (a truncated file or a missing import, for example)"
		return res, nil
	}
	if err := load(path, fixed); err != nil {
		res.Reason = "escaping " + strconv.Itoa(res.Escaped) + " quote(s) does not make it load: " + describe(fixed, err)
		return res, nil
	}
	res.Status, res.Spans, res.Fixed = StatusRepairable, spans, fixed
	return res, nil
}

// Apply writes a repairable result: it takes the project lock, copies the
// original to a backup beside it, then replaces the file atomically. The backup
// is named <file>.bak-<timestamp>; its extension is not .ble, so the project
// does not list it as a design.
func Apply(res *Result, now time.Time) error {
	lock, err := acquireProject(projectRoot(res.Path))
	if err != nil {
		return err
	}
	defer func() { _ = lock.Release() }()
	return Write(res, now)
}

// Write is Apply for a caller that already holds the file's project, such as
// the desktop app with the project open.
func Write(res *Result, now time.Time) error {
	if res.Status != StatusRepairable {
		return fmt.Errorf("%s: nothing to apply (%s)", res.Path, res.Status)
	}
	orig, err := os.ReadFile(res.Path)
	if err != nil {
		return fmt.Errorf("read %s: %w", res.Path, err)
	}
	info, err := os.Stat(res.Path)
	if err != nil {
		return fmt.Errorf("stat %s: %w", res.Path, err)
	}
	backup := res.Path + ".bak-" + now.Format(BackupTimeLayout)
	if err := appdata.WriteFileAtomic(backup, orig, info.Mode().Perm()); err != nil {
		return fmt.Errorf("write backup %s: %w", backup, err)
	}
	if err := appdata.WriteFileAtomic(res.Path, res.Fixed, info.Mode().Perm()); err != nil {
		return fmt.Errorf("write %s: %w", res.Path, err)
	}
	res.Status, res.Backup = StatusRepaired, backup
	return nil
}

// acquireProject takes the project lock, waiting briefly for a holder to let go:
// repairs of several files of one project, run in parallel, hold it only while
// they write.
func acquireProject(root string) (*projectlock.Lock, error) {
	deadline := time.Now().Add(lockWait)
	for {
		lock, err := projectlock.Acquire(root, projectlock.Holder{Kind: projectlock.KindTools})
		if err == nil || !projectlock.IsHeld(err) || time.Now().After(deadline) {
			return lock, err
		}
		time.Sleep(lockRetry)
	}
}

// projectRoot is the project a design file belongs to: the folder whose
// .blueline folder holds it, else the file's own folder.
func projectRoot(path string) string {
	if root, ok := projects.RootOf(path); ok {
		return root
	}
	dir, _ := filepath.Abs(filepath.Dir(path))
	return dir
}

// Files lists the design files to check for target: the file itself when it is
// a .ble file (any other file is skipped, so a shell glob such as * can be
// passed whole), or the .ble and .lib.ble files of a folder, libraries first so
// designs that import them are checked after. A project folder or its
// .blueline folder is searched at any depth, any other folder is not.
func Files(target string) ([]string, error) {
	info, err := os.Stat(target)
	if err != nil {
		return nil, fmt.Errorf("stat %s: %w", target, err)
	}
	if !info.IsDir() {
		if !isBle(target) {
			return nil, nil
		}
		return []string{target}, nil
	}
	files, err := folderFiles(target)
	if err != nil {
		return nil, err
	}
	var libs, designs []string
	for _, p := range files {
		if strings.HasSuffix(strings.ToLower(p), ".lib.ble") {
			libs = append(libs, p)
		} else {
			designs = append(designs, p)
		}
	}
	return append(libs, designs...), nil
}

func folderFiles(target string) ([]string, error) {
	if filepath.Base(filepath.Clean(target)) == projects.DesignDirName {
		return projects.DesignFiles(filepath.Dir(filepath.Clean(target)))
	}
	if isDir(filepath.Join(target, projects.DesignDirName)) {
		return projects.DesignFiles(target)
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", target, err)
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && isBle(e.Name()) {
			files = append(files, filepath.Join(target, e.Name()))
		}
	}
	return files, nil
}

func isBle(name string) bool {
	return strings.EqualFold(filepath.Ext(name), ".ble")
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}
