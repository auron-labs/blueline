package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"penpoc/internal/pen"
)

func fakeAgentCLI(t *testing.T, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell process fixture requires Unix")
	}
	path := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nset -eu\n"+body), 0700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAgentCommandAndResponse(t *testing.T) {
	reply := Reply{Summary: "Added a frame", Document: `{"version":"2.22","children":[{"id":"frame","type":"frame","width":200,"height":100}]}`}
	raw, _ := json.Marshal(reply)
	executable := fakeAgentCLI(t, `test "$1" = exec
shift
model= sandbox= output= ignored= rules= ephemeral=
while [ "$#" -gt 0 ]; do
 case "$1" in
 --model) shift; model=$1;;
 --sandbox) shift; sandbox=$1;;
 --output-last-message) shift; output=$1;;
 --ignore-user-config) ignored=yes;;
 --ignore-rules) rules=yes;;
 --ephemeral) ephemeral=yes;;
 esac
 shift
done
test "$model" = gpt-6.1-sol
test "$sandbox" = read-only
test "$ignored$rules$ephemeral" = yesyesyes
prompt=$(cat)
test "$prompt" = 'A real request'
cat > "$output" <<'RESPONSE'
`+string(raw)+"\nRESPONSE\n")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got, err := (Provider{executable: executable, codex: true}).Run(ctx, "A real request", "")
	if err != nil {
		t.Fatal(err)
	}
	if got != reply {
		t.Fatalf("response=%+v", got)
	}
	if ctx.Err() != nil {
		t.Fatalf("successful run canceled request: %v", ctx.Err())
	}
}

func TestAgentCommandFailuresAndCancel(t *testing.T) {
	t.Run("provider error", func(t *testing.T) {
		_, err := runAgent(context.Background(), fakeAgentCLI(t, "echo 'Sign in with codex login' >&2\nexit 1\n"), "request", "")
		if err == nil || !strings.Contains(err.Error(), "codex login") {
			t.Fatalf("error=%v", err)
		}
	})
	t.Run("cancel process tree", func(t *testing.T) {
		executable := fakeAgentCLI(t, "sleep 60 &\nwait\n")
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { _, err := runAgent(ctx, executable, "request", ""); done <- err }()
		time.AfterFunc(50*time.Millisecond, cancel)
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("error=%v", err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("cancel left process running")
		}
	})
	t.Run("bad image", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "reference.png")
		_ = os.WriteFile(path, []byte("not an image"), 0600)
		_, err := runAgent(context.Background(), fakeAgentCLI(t, "exit 0\n"), "request", path)
		if err == nil || !strings.Contains(err.Error(), "PNG or JPEG") {
			t.Fatalf("error=%v", err)
		}
	})
}

func TestAgentDocumentValidation(t *testing.T) {
	before, _ := pen.NewDocument().Bytes()
	for name, text := range map[string]string{
		"invalid JSON":      `{`,
		"duplicate id":      `{"version":"2.22","children":[{"id":"a","type":"frame"},{"id":"a","type":"frame"}]}`,
		"null node":         `{"version":"2.22","children":[null]}`,
		"nested properties": `{"version":"2.22","children":[{"id":"a","type":"rectangle","properties":{"width":120}}]}`,
		"null nested node":  `{"version":"2.22","children":[{"id":"a","type":"frame","children":[null]}]}`,
		"missing ref":       `{"version":"2.22","children":[{"id":"a","type":"ref","ref":"missing"}]}`,
		"new import":        `{"version":"2.22","imports":{"secret":"/other/document.pen"},"children":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseDocument(text, before, ""); err == nil {
				t.Fatal("invalid proposal accepted")
			}
		})
	}
}

func TestAgentApplyPreservesAssetsAndUndo(t *testing.T) {
	dir := t.TempDir()
	lib := `{"version":"2.22","children":[{"id":"card","type":"frame","reusable":true}]}`
	if err := os.WriteFile(filepath.Join(dir, "library.pen"), []byte(lib), 0600); err != nil {
		t.Fatal(err)
	}
	original := `{"version":"2.22","imports":{"lib":"library.pen"},"children":[{"id":"photo","type":"rectangle","width":80,"fill":{"type":"image","url":"./assets/photo.png"}},{"id":"instance","type":"ref","ref":"lib:card"}]}`
	doc, err := pen.Parse(strings.NewReader(original), dir)
	if err != nil {
		t.Fatal(err)
	}
	ws := pen.NewWorkspace(doc)
	before, _ := doc.Bytes()
	updated := strings.Replace(original, `"width":80`, `"width":120`, 1)
	candidate, err := ParseDocument(updated, before, dir)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := ApplyDocument(ws, before, dir, candidate)
	if err != nil || !changed {
		t.Fatalf("changed=%t error=%v", changed, err)
	}
	if doc.Dir() != dir || doc.Imports["lib"] != "library.pen" {
		t.Fatalf("asset base/import changed")
	}
	doc.EachNode(func(n *pen.Node) bool {
		if n.Doc() != doc {
			t.Fatalf("node %s still belongs to the proposal document", n.ID)
		}
		return true
	})
	data, _ := doc.Bytes()
	if !bytes.Contains(data, []byte(`./assets/photo.png`)) {
		t.Fatalf("relative image lost: %s", data)
	}
	if ws.UndoLabel() != "Agent changes" {
		t.Fatalf("undo label=%q", ws.UndoLabel())
	}
	ws.Undo()
	restored, _ := doc.Bytes()
	if !bytes.Equal(restored, before) {
		t.Fatalf("undo failed: %s", restored)
	}
	ws.Redo()
	if doc.Find("photo").NumOr("width", 0) != 120 {
		t.Fatal("redo failed")
	}
}

func TestAgentApplyRejectsConcurrentEdits(t *testing.T) {
	for _, mode := range []string{"edit", "directory", "gesture"} {
		t.Run(mode, func(t *testing.T) {
			doc := pen.NewDocument()
			ws := pen.NewWorkspace(doc)
			before, _ := doc.Bytes()
			candidate, err := ParseDocument(`{"version":"2.22","children":[{"id":"new","type":"frame"}]}`, before, "")
			if err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "edit":
				_ = ws.EditSimple("User edit", func(d *pen.Document) { d.Children = append(d.Children, &pen.Node{ID: "user", Type: "frame"}) })
			case "directory":
				doc.SetDir(t.TempDir())
			case "gesture":
				ws.BeginGesture()
			}
			current, _ := doc.Bytes()
			if _, err := ApplyDocument(ws, before, "", candidate); err == nil {
				t.Fatal("stale result applied")
			}
			after, _ := doc.Bytes()
			if !bytes.Equal(current, after) {
				t.Fatal("rejected proposal changed document")
			}
		})
	}
}

func TestAgentLiveCodex(t *testing.T) {
	if os.Getenv("PENPOC_TEST_LIVE_AGENT") != "1" {
		t.Skip("set PENPOC_TEST_LIVE_AGENT=1 to exercise the signed-in provider")
	}
	executable, err := exec.LookPath("codex")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	reference := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			reference.Set(x, y, color.RGBA{0, 0, 255, 255})
		}
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, reference); err != nil {
		t.Fatal(err)
	}
	attachment := filepath.Join(t.TempDir(), "reference.png")
	if err := os.WriteFile(attachment, encoded.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	reply, err := runAgent(ctx, executable, Instructions+`\nCurrent document: {"version":"2.22","children":[]}\nUser request: Add one blue rectangle id=blue with width=120 and height=80. Use the reference image as the fill color.`, attachment)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := pen.NewDocument().Bytes()
	candidate, err := ParseDocument(reply.Document, before, "")
	if err != nil {
		t.Fatal(err)
	}
	if candidate.Find("blue") == nil {
		t.Fatalf("requested rectangle missing: %s", reply.Document)
	}
	if node := candidate.Find("blue"); node.Type != "rectangle" || node.NumOr("width", 0) != 120 || node.NumOr("height", 0) != 80 {
		t.Fatalf("requested rectangle dimensions/type differ: %s", reply.Document)
	}
	t.Log(reply.Summary)
}
