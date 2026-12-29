package implementation

import (
	"context"
	"os/exec"
	"strings"
	"testing"
)

func (p project) git(t *testing.T, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), "git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...) //nolint:gosec // test helper running git with fixed arguments
	cmd.Dir = p.root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func (p project) commit(t *testing.T) {
	t.Helper()
	p.git(t, "add", "-A")
	p.git(t, "commit", "-m", "x")
}

// detail is the Detail of the button link against the files on disk.
func (p project) detail(t *testing.T) Detail {
	t.Helper()
	f, err := Load(p.root)
	if err != nil {
		t.Fatal(err)
	}
	link, _ := f.Find(p.design, "button")
	d, err := LoadDesign(p.root, p.design)
	if err != nil {
		t.Fatal(err)
	}
	check, err := link.Check(p.root, d)
	if err != nil {
		t.Fatal(err)
	}
	return link.Detail(p.root, p.root, d, check)
}

func gitProject(t *testing.T) project {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	p := newProject(t, true)
	p.git(t, "init", "-q")
	return p
}

func TestDetailCodeLinesSinceTheCommittedStamp(t *testing.T) {
	p := gitProject(t)
	p.commit(t)
	p.mark(t, "button", "src/Button.tsx")
	p.write(t, "src/Button.tsx", "export const Button = () => null\nconst a = 1\nconst b = 2\n")
	p.commit(t)
	p.write(t, "src/Button.tsx", "export const Button = () => null\nconst b = 2\n")

	got := p.detail(t)
	if len(got.Code) != 1 || got.Code[0].Path != "src/Button.tsx" || got.Code[0].Base == "" || got.Code[0].Added != 1 || got.Code[0].Removed != 0 {
		t.Fatalf("code detail: %+v", got.Code)
	}
}

func TestDetailHasNoBaseForAStampThatWasNeverCommitted(t *testing.T) {
	p := gitProject(t)
	p.commit(t)
	p.write(t, "src/Button.tsx", "stamped but not committed\n")
	p.mark(t, "button", "src/Button.tsx")
	p.write(t, "src/Button.tsx", "edited again\n")
	p.commit(t)

	if got := p.detail(t); len(got.Code) != 0 {
		t.Fatalf("detail without a base: %+v", got.Code)
	}
}

func TestDetailListsDesignChanges(t *testing.T) {
	p := gitProject(t)
	p.mark(t, "home", "src/Button.tsx")
	p.commit(t)
	f, err := Load(p.root)
	if err != nil {
		t.Fatal(err)
	}

	edited := strings.Replace(homeDesign, `"fill": "#FFFFFF"`, `"fill": "#000000"`, 1)
	edited = strings.Replace(edited, `{"id": "cta", "type": "ref", "name": "Call to action", "ref": "button"}`,
		`{"id": "sub", "type": "text", "content": "Hi"}`, 1)
	p.write(t, ".blueline/Home.ble", edited)

	link, _ := f.Find(p.design, "home")
	d, err := LoadDesign(p.root, p.design)
	if err != nil {
		t.Fatal(err)
	}
	check, err := link.Check(p.root, d)
	if err != nil || check.Status != DesignAhead {
		t.Fatalf("check: %+v, %v", check, err)
	}
	got := link.Detail(p.root, p.root, d, check).Design
	if got == nil {
		t.Fatal("no design detail")
	}
	want := map[string]bool{"cta removed": true, "sub added": true, "home changed fill": true, "home changed children": true}
	for _, c := range got.Changes {
		delete(want, strings.TrimSpace(c.Layer+" "+c.Change+" "+c.Property))
		if c.Layer == "home" && c.Property == "fill" && (c.Before != "#FFFFFF" || c.After != "#000000") {
			t.Errorf("fill change: %+v", c)
		}
	}
	if len(want) != 0 || got.Total != len(got.Changes) {
		t.Fatalf("changes %+v, missing %v", got, want)
	}
}

func TestDetailOutsideGit(t *testing.T) {
	p := newProject(t, true)
	p.mark(t, "button", "src/Button.tsx")
	p.write(t, "src/Button.tsx", "changed\n")
	if got := p.detail(t); got.Code != nil || got.Design != nil {
		t.Fatalf("detail without git: %+v", got)
	}
}
