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
	"strings"

	"github.com/auron-labs/mygo-framework/v2/errorreport"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"golang.org/x/image/draw"
)

// maxPastedImageEdge is the long edge Claude resizes images down to, so any
// larger paste only costs upload.
const maxPastedImageEdge = 1568

func (p *agentPanel) addAttachments(paths []string) string {
	var refused []string
	p.attachments, refused = toolhost.AcceptAttachments(p.attachments, paths)
	return strings.Join(refused, "\n")
}

// pasteIntoPrompt attaches files or an image on the clipboard; anything else
// pastes as text.
func (p *agentPanel) pasteIntoPrompt(text string) bool {
	if files, err := mygo.Clipboard.ReadFiles(); err == nil && len(files) > 0 {
		p.notice = p.addAttachments(files)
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
	p.attachPastedImage(data)
	return true
}

func (p *agentPanel) attachPastedImage(data []byte) {
	dir, err := os.MkdirTemp("", "blueline-paste-")
	if err != nil {
		p.notice = err.Error()
		return
	}
	data, ext := shrinkPastedImage(data)
	path := filepath.Join(dir, fmt.Sprintf("pasted-image-%d%s", len(p.attachments)+1, ext))
	if err := os.WriteFile(path, data, 0o600); err != nil {
		_ = os.RemoveAll(dir)
		p.notice = err.Error()
		return
	}
	before := len(p.attachments)
	p.notice = p.addAttachments([]string{path})
	if len(p.attachments) == before {
		_ = os.RemoveAll(dir)
		return
	}
	p.attachments[before].Pasted = true
}

// shrinkPastedImage returns the bytes to attach for a clipboard PNG and their
// file extension. It keeps the original when it can't be decoded or when
// re-encoding doesn't make it smaller.
func shrinkPastedImage(data []byte) ([]byte, string) {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return data, ".png"
	}
	opaquer, ok := img.(interface{ Opaque() bool })
	opaque := ok && opaquer.Opaque()
	size := img.Bounds().Size()
	if edge := max(size.X, size.Y); edge > maxPastedImageEdge {
		scale := float64(maxPastedImageEdge) / float64(edge)
		width := max(1, int(math.Round(float64(size.X)*scale)))
		height := max(1, int(math.Round(float64(size.Y)*scale)))
		scaled := image.NewRGBA(image.Rect(0, 0, width, height))
		draw.CatmullRom.Scale(scaled, scaled.Bounds(), img, img.Bounds(), draw.Src, nil)
		img = scaled
	}
	var out bytes.Buffer
	ext := ".png"
	if opaque {
		ext = ".jpg"
		err = jpeg.Encode(&out, img, &jpeg.Options{Quality: 85})
	} else {
		err = (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, img)
	}
	if err != nil || out.Len() >= len(data) {
		return data, ".png"
	}
	return out.Bytes(), ext
}

func discardPasted(list []toolhost.Attachment) {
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
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("editorApp.attachAgentFiles", "editor")
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: "Attach files", Multiple: true})
		win.Update(func() {
			if a.panel().closed || a.panel().running {
				return
			}
			if err != nil {
				a.panel().notice = err.Error()
			} else {
				a.panel().notice = a.panel().addAttachments(paths)
			}
		})
	}()
}
