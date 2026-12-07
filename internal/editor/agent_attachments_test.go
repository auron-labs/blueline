package editor

import (
	"blueline/internal/agent"
	"blueline/internal/ble"
	"blueline/internal/toolhost"
	"bytes"
	"image"
	"image/png"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/auron-labs/mygo/ui"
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

// pasteImage runs a paste to completion, applying its result as the UI thread
// would.
func pasteImage(p *agentPanel, data []byte) {
	main := make(chan func(), 1)
	p.pasteImage(data, func(f func()) { main <- f })
	(<-main)()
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
	pasteImage(p, pngBytes(t))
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

func TestLargePastedImageIsShrunk(t *testing.T) {
	// Noise, so that neither encoding gets away with flat areas.
	noise := func(alpha byte) *image.NRGBA {
		img := image.NewNRGBA(image.Rect(0, 0, 2000, 1000))
		_, _ = rand.NewChaCha8([32]byte{}).Read(img.Pix)
		for i := 3; i < len(img.Pix); i += 4 {
			img.Pix[i] = alpha
		}
		return img
	}
	// A flat checkerboard packs so well that resizing it makes a bigger file.
	checks := image.NewGray(image.Rect(0, 0, 2000, 1000))
	for i := range checks.Pix {
		if (i%checks.Stride/8+i/checks.Stride/8)%2 == 0 {
			checks.Pix[i] = 0xff
		}
	}
	for _, tc := range []struct {
		name    string
		src     image.Image
		smaller bool // the attachment is also smaller than the paste
	}{
		{"opaque", noise(0xff), true},
		{"transparent", noise(0x80), true},
		{"flat opaque", checks, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var original bytes.Buffer
			if err := png.Encode(&original, tc.src); err != nil {
				t.Fatal(err)
			}
			p := &agentPanel{}
			pasteImage(p, original.Bytes())
			t.Cleanup(func() { discardPasted(p.attachments) })
			if len(p.attachments) != 1 {
				t.Fatalf("attachments: %+v, notice %q", p.attachments, p.notice)
			}
			path := p.attachments[0].Path
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			config, format, err := image.DecodeConfig(bytes.NewReader(data))
			if err != nil || config.Width != 1568 || config.Height != 784 {
				t.Fatalf("format %q, %dx%d, err %v", format, config.Width, config.Height, err)
			}
			if want := map[string]string{"jpeg": ".jpg", "png": ".png"}[format]; filepath.Ext(path) != want {
				t.Fatalf("%s holds %s", filepath.Base(path), format)
			}
			if tc.name == "opaque" && format != "jpeg" || tc.name == "transparent" && format != "png" {
				t.Fatalf("encoded as %s", format)
			}
			if (len(data) < original.Len()) != tc.smaller {
				t.Fatalf("%d bytes, original %d", len(data), original.Len())
			}
		})
	}
}

func TestSendWaitsForAPastedImage(t *testing.T) {
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	a.agent.setProviders([]agent.Provider{{Name: "First · ACP"}}, nil)
	main := make(chan func(), 1)
	paste := func() {
		a.agent.prompt = "Match this"
		a.agent.pasteImage(pngBytes(t), func(f func()) { main <- f })
	}
	t.Cleanup(func() { discardPasted(a.agent.attachments) })

	paste()
	if !a.sendBlocked() {
		t.Fatal("Send enabled before the image was attached")
	}
	(<-main)()
	if a.sendBlocked() || len(a.agent.attachments) != 1 {
		t.Fatalf("after the paste: blocked %t, attachments %+v", a.sendBlocked(), a.agent.attachments)
	}

	paste()
	a.agent.newConversation()
	(<-main)()
	if a.agent.pasting != 0 || len(a.agent.attachments) != 0 {
		t.Fatalf("a new conversation got the old paste: %+v", a.agent.attachments)
	}
}

func TestPastedDataThatIsNotAnImageIsRefused(t *testing.T) {
	p := &agentPanel{}
	pasteImage(p, []byte{0, 1, 2})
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
	pasteImage(&a.agent, pngBytes(t))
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
