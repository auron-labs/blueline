package editor

import (
	"blueline/internal/toolhost"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/auron-labs/mygo-framework/v2/errorreport"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
)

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
	path := filepath.Join(dir, fmt.Sprintf("pasted-image-%d.png", len(p.attachments)+1))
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
