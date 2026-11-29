package editor

import (
	"blueline/internal/ble"
	"blueline/internal/toolhost"
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func writeAttachmentFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func pngBytes(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestAgentComposerAcceptsDroppedFilesAndRejectsBinary(t *testing.T) {
	notes := writeAttachmentFile(t, "notes.md", []byte("# Notes\n"))
	source := writeAttachmentFile(t, "main.zig", []byte("const x = 1;\n"))
	shot := writeAttachmentFile(t, "ref.png", pngBytes(t))
	blob := writeAttachmentFile(t, "data.bin", []byte("abc\x00def"))
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	tt := ui.NewTester(func(c *ui.Context) { applyAppearance(c); a.agentView(c) }, 320, 900)
	tt.Frame()
	// Anywhere on the panel attaches, so a file meant for the agent never lands on the canvas.
	if !tt.DropFiles(160, 100, notes) {
		t.Fatal("the transcript did not take the drop")
	}
	tt.Frame()
	if !tt.DropFiles(160, 780, notes, source, shot, blob) {
		t.Fatal("the composer did not take the drop")
	}
	tt.Frame()
	for _, name := range []string{"notes.md", "main.zig", "ref.png"} {
		if !tt.HasText(name) {
			t.Fatalf("%s not listed", name)
		}
	}
	if !strings.Contains(a.agent.notice, "data.bin") || len(a.agent.attachments) != 3 {
		t.Fatalf("notice=%q attachments=%d", a.agent.notice, len(a.agent.attachments))
	}
	if err := tt.Click("Remove main.zig"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("main.zig") || len(a.agent.attachments) != 2 {
		t.Fatal("removed file still attached")
	}
}

func TestPastedImageIsAttachedAndDiscarded(t *testing.T) {
	p := &agentPanel{}
	p.attachPastedImage(pngBytes(t))
	if len(p.attachments) != 1 || !p.attachments[0].Pasted {
		t.Fatalf("attachments: %+v, notice %q", p.attachments, p.notice)
	}
	path := p.attachments[0].Path
	images, _, err := toolhost.ReadAttachments(p.attachments)
	if err != nil || len(images) != 1 || images[0] != path {
		t.Fatalf("images %v, err %v", images, err)
	}
	discardPasted(p.attachments)
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatalf("temporary folder remains: %v", err)
	}
}

func TestPastedDataThatIsNotAnImageIsRefused(t *testing.T) {
	p := &agentPanel{}
	p.attachPastedImage([]byte{0, 1, 2})
	if len(p.attachments) != 0 || p.notice == "" {
		t.Fatalf("attachments %+v, notice %q", p.attachments, p.notice)
	}
}

func TestAgentComposerKeepsFocusWhenAnAttachmentIsAdded(t *testing.T) {
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	tt := ui.NewTester(func(c *ui.Context) { applyAppearance(c); a.agentView(c) }, 320, 900)
	tt.Frame()
	if err := tt.Click("Message to agent"); err != nil {
		t.Fatal(err)
	}
	tt.Type("see ")
	// A pasted image lands as a row above the prompt card.
	a.agent.attachPastedImage(pngBytes(t))
	t.Cleanup(func() { discardPasted(a.agent.attachments) })
	tt.Frame()
	if !tt.Focused("Message to agent") {
		t.Fatal("the prompt lost the keyboard focus")
	}
	tt.Type("this")
	if a.agent.prompt != "see this" {
		t.Fatalf("prompt = %q", a.agent.prompt)
	}
	// So does a notice, as when a pasted file is refused.
	a.agent.notice = "data.bin is not a text file or image"
	tt.Frame()
	if !tt.Focused("Message to agent") {
		t.Fatal("a notice took the keyboard focus from the prompt")
	}
}
