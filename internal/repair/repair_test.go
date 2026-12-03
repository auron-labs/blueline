package repair

import (
	"blueline/internal/ble"
	"blueline/internal/projectlock"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func doc(content string) string {
	return `{"version":"1","children":[{"id":"t","type":"text","content":"` + content + `"}]}`
}

func TestEscape(t *testing.T) {
	cases := []struct {
		name, in, want string
		escaped        int
	}{
		{"quoted word", `{"a":"Edit route "coder"","b":1}`, `{"a":"Edit route \"coder\"","b":1}`, 2},
		{"ends with quote then comma", `{"a":"x \"y\"","b":"z"}`, `{"a":"x \"y\"","b":"z"}`, 0},
		{"existing escapes kept", `{"a":"a \" b "c" \\"}`, `{"a":"a \" b \"c\" \\"}`, 2},
		{"comment between", `{"a":"x" /* "c" */, "b":"p "q" r"} // "z"`, `{"a":"x" /* "c" */, "b":"p \"q\" r"} // "z"`, 2},
		{"eof", `"a "b" c"`, `"a \"b\" c"`, 2},
		{"valid untouched", `{"a":["b","c"],"d":{"e":"f"}}`, `{"a":["b","c"],"d":{"e":"f"}}`, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, spans := Escape([]byte(c.in))
			total := 0
			for _, s := range spans {
				total += s.Escaped
			}
			if string(got) != c.want || total != c.escaped {
				t.Errorf("got %s (%d escaped), want %s (%d)", got, total, c.want, c.escaped)
			}
		})
	}
}

func TestEscapeSpanLine(t *testing.T) {
	_, spans := Escape([]byte("{\n\"a\":1,\n\"b\":\"x \"y\" z\"}"))
	if len(spans) != 1 || spans[0].Line != 3 || spans[0].Escaped != 2 || !strings.Contains(spans[0].Context, `\"y\"`) {
		t.Fatalf("spans = %+v", spans)
	}
}

func write(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPlanApplyRepairsCorruptDesigns(t *testing.T) {
	cases := map[string]struct{ in, want string }{
		"quoted word":    {`Edit route "coder"`, `Edit route "coder"`},
		"quote at start": {`"Hi" there`, `"Hi" there`},
		"quote at end":   {`say "bye"`, `say "bye"`},
		"mixed escapes":  {`a \"b\" "c"`, `a "b" "c"`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			p := write(t, dir, "d.ble", doc(c.in))
			res, err := Plan(p)
			if err != nil || res.Status != StatusRepairable || res.Escaped == 0 || res.Problem == "" {
				t.Fatalf("plan = %+v, %v", res, err)
			}
			if after, _ := os.ReadFile(p); string(after) != doc(c.in) {
				t.Fatal("Plan wrote the file")
			}
			if err := Apply(res, time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)); err != nil {
				t.Fatal(err)
			}
			f, err := os.Open(p)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = f.Close() }()
			d, err := ble.Parse(f, dir)
			if err != nil {
				t.Fatal(err)
			}
			if got := d.Find("t").Value("content"); got != c.want {
				t.Errorf("content = %q, want %q", got, c.want)
			}
			if bak, _ := os.ReadFile(p + ".bak-20260102T030405"); string(bak) != doc(c.in) {
				t.Errorf("backup = %q", bak)
			}
			if res.Status != StatusRepaired {
				t.Errorf("status = %s", res.Status)
			}
		})
	}
}

func TestApplyWaitsForProjectLock(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	dir := t.TempDir()
	p := write(t, dir, "d.ble", doc(`Edit route "coder"`))
	res, err := Plan(p)
	if err != nil || res.Status != StatusRepairable {
		t.Fatalf("plan = %+v, %v", res, err)
	}
	held, err := projectlock.Acquire(dir, projectlock.Holder{Kind: projectlock.KindTools})
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(200*time.Millisecond, func() { _ = held.Release() })
	if err := Apply(res, time.Now()); err != nil {
		t.Fatalf("Apply did not wait for the lock: %v", err)
	}
}

// The desktop app repairs a design of a project it already holds.
func TestWriteRepairsHeldProject(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	dir := t.TempDir()
	p := write(t, dir, "d.ble", doc(`Edit route "coder"`))
	res, err := Plan(p)
	if err != nil || res.Status != StatusRepairable {
		t.Fatalf("plan = %+v, %v", res, err)
	}
	held, err := projectlock.Acquire(dir, projectlock.Holder{Kind: projectlock.KindDesktop})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Release() }()
	if err := Write(res, time.Now()); err != nil {
		t.Fatal(err)
	}
	if again, err := Plan(p); err != nil || again.Status != StatusValid {
		t.Fatalf("after Write: %+v, %v", again, err)
	}
}

func TestPlanLeavesValidFileAlone(t *testing.T) {
	p := write(t, t.TempDir(), "d.ble", doc(`say \"hi\", ok`))
	res, err := Plan(p)
	if err != nil || res.Status != StatusValid {
		t.Fatalf("plan = %+v, %v", res, err)
	}
}

func TestPlanReportsUnrepairable(t *testing.T) {
	cases := map[string]string{
		"truncated":            `{"version":"1","children":[{"id":"t","type":"text","content":"a"`,
		"wrong version":        `{"version":"9","children":[{"id":"t","type":"text","content":"a "b" c"}]}`,
		"quotes not the cause": `{"version":"1","children":[{"id":"t","type":"text","content":"a "b" c"},]}`,
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			p := write(t, dir, "d.ble", in)
			res, err := Plan(p)
			if err != nil || res.Status != StatusFailed || res.Reason == "" || res.Fixed != nil {
				t.Fatalf("plan = %+v, %v", res, err)
			}
			if err := Apply(res, time.Now()); err == nil {
				t.Error("Apply accepted an unrepairable result")
			}
			if after, _ := os.ReadFile(p); string(after) != in {
				t.Error("file changed")
			}
		})
	}
}

func TestFilesSkipsBackupsAndOtherFiles(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.ble", "")
	write(t, dir, "L.lib.ble", "")
	write(t, dir, "a.ble.bak-20260102T030405", "")
	write(t, dir, "notes.txt", "")
	got, err := Files(dir)
	if err != nil || len(got) != 2 || filepath.Base(got[0]) != "L.lib.ble" || filepath.Base(got[1]) != "a.ble" {
		t.Fatalf("files = %v, %v", got, err)
	}
}
