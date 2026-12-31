package editor

import (
	"blueline/internal/toolhost"
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/transfer"
	"golang.org/x/image/draw"
)

// maxPastedImageEdge is the long edge Claude resizes images down to, so any
// larger paste only costs upload.
const maxPastedImageEdge = 1568

// preparingFiles are files read or converted in the background before they are
// attached.
type preparingFiles struct {
	names  []string
	attach func() // attaches the files; set once they are read
}

// prepareAttachments attaches the files read returns, plus a message for each
// one it refused. read runs off the UI thread, and the composer shows the files
// under names until then. Sending waits for them, and a draft discarded
// meanwhile does not get them.
func (p *agentPanel) prepareAttachments(post func(func()), names []string, read func() ([]toolhost.Attachment, []string)) {
	batch, draft := &preparingFiles{names: names}, p.draft
	p.preparing = append(p.preparing, batch)
	inBackground(post, "agentPanel.prepareAttachments", func() func() {
		accepted, refused := read()
		return func() {
			batch.attach = func() {
				if p.closed || p.draft != draft {
					discardPasted(accepted)
					return
				}
				before := len(p.attachments)
				attached, over := toolhost.AddAttachments(p.attachments, accepted)
				p.attachments, p.notice = attached, strings.Join(append(refused, over...), "\n")
				discardPasted(slices.DeleteFunc(accepted, func(a toolhost.Attachment) bool {
					return slices.ContainsFunc(attached[before:], func(kept toolhost.Attachment) bool { return kept.Path == a.Path })
				}))
			}
			// Files are attached in the order they were added, whichever was
			// read first, so the message shown is the last addition's.
			for len(p.preparing) > 0 && p.preparing[0].attach != nil {
				p.preparing[0].attach()
				p.preparing = p.preparing[1:]
			}
		}
	})
}

// attachFiles attaches the files the person dropped, pasted or chose.
func (p *agentPanel) attachFiles(post func(func()), paths []string) {
	if len(paths) == 0 {
		return
	}
	names := make([]string, len(paths))
	for i, path := range paths {
		names[i] = filepath.Base(path)
	}
	p.prepareAttachments(post, names, func() ([]toolhost.Attachment, []string) { return toolhost.AcceptAttachments(paths) })
}

// pasteIntoPrompt attaches files or an image on the clipboard; anything else
// pastes as text.
func (a *editorApp) pasteIntoPrompt(text string) bool {
	p := a.panel()
	if files, err := mygo.Clipboard.ReadFiles(); err == nil && len(files) > 0 {
		p.attachFiles(a.cv.runOnMain, files)
		return true
	}
	if text != "" {
		return false
	}
	data, err := mygo.Clipboard.ReadFormat(transfer.PNG)
	if errors.Is(err, transfer.ErrFormat) {
		return false
	}
	if err != nil {
		p.notice = err.Error()
		return true
	}
	p.pasteImage(a.cv.runOnMain, data)
	return true
}

// pasteImage attaches a clipboard image, shrunk.
func (p *agentPanel) pasteImage(post func(func()), data []byte) {
	name := fmt.Sprintf("pasted-image-%d", len(p.attachments)+len(p.preparing)+1)
	p.prepareAttachments(post, []string{name}, func() ([]toolhost.Attachment, []string) {
		path, err := savePastedImage(name, data)
		if err != nil {
			return nil, []string{err.Error()}
		}
		accepted, refused := toolhost.AcceptAttachments([]string{path})
		if len(accepted) == 0 {
			_ = os.RemoveAll(filepath.Dir(path))
			return nil, refused
		}
		accepted[0].Pasted = true
		return accepted, refused
	})
}

// savePastedImage writes a clipboard image, shrunk, to a temporary folder of
// its own.
func savePastedImage(name string, data []byte) (string, error) {
	shrunk, ext := shrinkPastedImage(data)
	dir, err := os.MkdirTemp("", "blueline-paste-")
	if err != nil {
		return "", fmt.Errorf("save the pasted image: %w", err)
	}
	path := filepath.Join(dir, name+ext)
	if err := os.WriteFile(path, shrunk, 0o600); err != nil {
		_ = os.RemoveAll(dir)
		return "", fmt.Errorf("save the pasted image: %w", err)
	}
	return path, nil
}

// shrinkPastedImage returns the bytes to attach for a clipboard PNG and their
// file extension. An image over the size cap is always replaced by a resized
// one; otherwise the original is kept unless re-encoding makes it smaller. It
// also keeps data it can't decode.
func shrinkPastedImage(data []byte) ([]byte, string) {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return data, ".png"
	}
	opaquer, ok := img.(interface{ Opaque() bool })
	opaque := ok && opaquer.Opaque()
	size := img.Bounds().Size()
	edge := max(size.X, size.Y)
	resize := edge > maxPastedImageEdge
	if resize {
		scale := float64(maxPastedImageEdge) / float64(edge)
		width := max(1, int(math.Round(float64(size.X)*scale)))
		height := max(1, int(math.Round(float64(size.Y)*scale)))
		scaled := image.NewRGBA(image.Rect(0, 0, width, height))
		draw.CatmullRom.Scale(scaled, scaled.Bounds(), img, img.Bounds(), draw.Src, nil)
		img = scaled
	}
	var asPNG bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&asPNG, img); err != nil {
		return data, ".png"
	}
	best, ext := asPNG.Bytes(), ".png"
	if opaque {
		var asJPEG bytes.Buffer
		if err := jpeg.Encode(&asJPEG, img, &jpeg.Options{Quality: 85}); err == nil && asJPEG.Len() < len(best) {
			best, ext = asJPEG.Bytes(), ".jpg"
		}
	}
	if !resize && len(best) >= len(data) {
		return data, ".png"
	}
	return best, ext
}

// discardPasted deletes the pasted images in list in the background.
func discardPasted(list []toolhost.Attachment) {
	if slices.ContainsFunc(list, func(a toolhost.Attachment) bool { return a.Pasted }) {
		list = slices.Clone(list)
		inBackground(nil, "discardPasted", func() func() {
			removePasted(list)
			return nil
		})
	}
}

// removePasted deletes the pasted images in list.
func removePasted(list []toolhost.Attachment) {
	for _, a := range list {
		if a.Pasted {
			_ = os.RemoveAll(filepath.Dir(a.Path))
		}
	}
}

func attachmentNames(list []toolhost.Attachment) string {
	names := make([]string, len(list))
	for i, a := range list {
		names[i] = a.Name()
	}
	return strings.Join(names, ", ")
}

func (a *editorApp) attachAgentFiles() {
	win := a.win
	inBackground(onWindow(win), "editorApp.attachAgentFiles", func() func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: "Attach files", Multiple: true})
		return func() {
			p := a.panel()
			switch {
			case p.closed:
			case err != nil:
				p.notice = err.Error()
			default:
				p.attachFiles(onWindow(win), paths)
			}
		}
	})
}
