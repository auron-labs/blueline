package jsrun

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MoeForge/moejs"
)

func TestImportsThatLeaveTheRootAreRefused(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "root")
	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, "outside.ts"), "export default 1;")
	write(filepath.Join(root, "inside.ts"), "export default 2;")
	if err := os.Symlink(filepath.Join(dir, "outside.ts"), filepath.Join(root, "link.ts")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	for name, spec := range map[string]string{
		"a parent folder":         "../outside.ts",
		"a link out of the root":  "./link.ts",
		"a parent then back down": "../root/../outside.ts",
	} {
		t.Run(name, func(t *testing.T) {
			write(filepath.Join(root, "main.ts"), `import x from "`+spec+`"; export default x;`)
			l, err := NewLoader(context.Background(), root, nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := l.Link(filepath.Join(root, "main.ts")); err == nil || !strings.Contains(err.Error(), "must stay inside") {
				t.Fatalf("error = %v, want the import refused", err)
			}
		})
	}
	write(filepath.Join(root, "main.ts"), `import x from "./inside.ts"; export default x;`)
	l, err := NewLoader(context.Background(), root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Link(filepath.Join(root, "main.ts")); err != nil {
		t.Fatalf("an import inside the root: %v", err)
	}
}

// Scripts lay out designs from Math.random, so its sequence for a seed is
// what existing designs show.
func TestSeededRandomIsStable(t *testing.T) {
	r, err := New(time.Second, errors.New("too slow"), Options{Seed: "rect-1"})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	script, err := moejs.CompileScript("test", "[Math.random(), Math.random(), Math.random()].join(' ')")
	if err != nil {
		t.Fatal(err)
	}
	v, err := r.RunScript(script)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := r.ToGo(v)
	if want := "0.8692220554221421 0.9857376620639116 0.4081485408823937"; got != want {
		t.Errorf("Math.random() for seed rect-1 = %v, want %s", got, want)
	}
}

func TestInvalidJSONNamesTheOffendingCharacter(t *testing.T) {
	err := Validate("data/rows.json", "{\n  \"a\": x\n}")
	if err == nil || !strings.HasPrefix(err.Error(), "data/rows.json:2:8: ") {
		t.Fatalf("error = %v, want the position of x", err)
	}
	if err := Validate("data/empty.json", ""); err == nil {
		t.Fatal("empty JSON validated")
	}
}

func TestMessageIsOneLine(t *testing.T) {
	r, err := New(time.Second, errors.New("too slow"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for src, want := range map[string]string{
		`throw new Error()`:           "Error",
		`throw new TypeError("a\nb")`: "TypeError: a",
		`throw "plain"`:               "plain",
	} {
		script, err := moejs.CompileScript("test", src)
		if err != nil {
			t.Fatal(err)
		}
		_, err = r.RunScript(script)
		exc, ok := errors.AsType[*moejs.Exception](err)
		if !ok {
			t.Fatalf("%s: err = %v, want an exception", src, err)
		}
		if got := Message(exc); got != want {
			t.Errorf("%s: Message = %q, want %q", src, got, want)
		}
	}
}
