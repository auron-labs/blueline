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
	p.pasteImage(func(f func()) { main <- f }, data)
	(<-main)()
}

func TestAgentComposerAcceptsDroppedFilesAndRejectsBinary(t *testing.T) {
	notes := writeAttachmentFile(t, "notes.md", []byte("# Notes\n"))
	source := writeAttachmentFile(t, "main.zig", []byte("const x = 1;\n"))
	shot := writeAttachmentFile(t, "ref.png", pngBytes(t))
	blob := writeAttachmentFile(t, "data.bin", []byte("abc\x00def"))
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	tt := newTester(func() { a.agentView() }, 320, 900)
	settle(tt)
	// Anywhere on the panel attaches, so a file meant for the agent never lands on the canvas.
	if !tt.DropFiles(pt(160, 100), notes) {
		t.Fatal("the transcript did not take the drop")
	}
	// Its name shows while it is read, so wait until it is attached: a drop
	// that finishes after a later one replaces that one's message.
	settleUntil(t, tt, func() bool { return len(a.agent.attachments) == 1 })
	if !tt.DropFiles(pt(160, 780), notes, source, shot, blob) {
		t.Fatal("the composer did not take the drop")
	}
	settleUntil(t, tt, func() bool { return len(a.agent.preparing) == 0 })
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

// The first file takes longer to read than the ones added after it.
func TestFilesAreAttachedInTheOrderTheyWereAdded(t *testing.T) {
	first := writeAttachmentFile(t, "first.md", []byte("one\n"))
	second := writeAttachmentFile(t, "second.md", []byte("two\n"))
	blob := writeAttachmentFile(t, "data.bin", []byte("abc\x00def"))
	p := &agentPanel{}
	main, read := make(chan func()), make(chan struct{})
	post := func(f func()) { main <- f }
	p.prepareAttachments(post, []string{"first.md"}, func() ([]toolhost.Attachment, []string) {
		<-read
		return toolhost.AcceptAttachments([]string{first})
	})
	p.attachFiles(post, []string{second, blob})
	(<-main)()
	if len(p.attachments) != 0 || len(p.preparing) != 2 {
		t.Fatalf("attached before the first file: %+v, %d still read", p.attachments, len(p.preparing))
	}
	close(read)
	(<-main)()
	if len(p.preparing) != 0 || len(p.attachments) != 2 || p.attachments[0].Path != first || p.attachments[1].Path != second {
		t.Fatalf("attachments %+v, %d still read", p.attachments, len(p.preparing))
	}
	if !strings.Contains(p.notice, "data.bin") {
		t.Fatalf("the refused file's message is gone: %q", p.notice)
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
	removePasted(p.attachments)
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
			t.Cleanup(func() { removePasted(p.attachments) })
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
	a.agent.setProviders(a.cv.sh.prefs, []agent.Provider{{Name: "First · ACP"}}, nil)
	main := make(chan func(), 1)
	paste := func() {
		a.agent.prompt = "Match this"
		a.agent.pasteImage(func(f func()) { main <- f }, pngBytes(t))
	}
	t.Cleanup(func() { removePasted(a.agent.attachments) })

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
	if len(a.agent.preparing) != 0 || len(a.agent.attachments) != 0 {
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
	tt := newTester(func() { a.agentView() }, 320, 900)
	settle(tt)
	if err := tt.Click("Message to agent"); err != nil {
		t.Fatal(err)
	}
	tt.Type("see ")
	// A pasted image lands as a row above the prompt card.
	pasteImage(&a.agent, pngBytes(t))
	t.Cleanup(func() { removePasted(a.agent.attachments) })
	settle(tt)
	if !tt.Focused("Message to agent") {
		t.Fatal("the prompt lost the keyboard focus")
	}
	tt.Type("this")
	if a.agent.prompt != "see this" {
		t.Fatalf("prompt = %q", a.agent.prompt)
	}
	// So does a notice, as when a pasted file is refused.
	a.agent.notice = "data.bin is not a text file or image"
	settle(tt)
	if !tt.Focused("Message to agent") {
		t.Fatal("a notice took the keyboard focus from the prompt")
	}
}
