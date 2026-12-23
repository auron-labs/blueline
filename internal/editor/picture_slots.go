package editor

import (
	"blueline/internal/ble"
	"blueline/internal/imagestore"
	"errors"
	"path/filepath"
	"strings"

	"github.com/auron-labs/mygo/ui"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/framework/errorreport"
)

// emptySlotAt returns the empty picture slot under a point in the canvas's
// own axes, the innermost when slots nest.
func (s *canvas) emptySlotAt(pt ble.Point) *ble.Expanded {
	for e := s.hitRaw(s.toDoc(pt)); e != nil; e = e.Parent {
		if _, ok := s.Doc.EmptyPictureSlot(e.Node, s.Doc.ThemeAt(e)); ok {
			return e
		}
	}
	return nil
}

// fillPictureSlot replaces a slot's fills with the image at src, stored with
// the document. The slot keeps its art direction.
func (s *canvas) fillPictureSlot(e *ble.Expanded, src string) error {
	url, _, err := imagestore.StoreFile(s.Doc.Dir(), src)
	if err != nil {
		return err
	}
	s.setFill(e, "Fill picture", []any{map[string]any{"type": "image", "url": url, "mode": "cover"}})
	return nil
}

// dropImage fills the empty picture slot under a window point with a dropped
// image, or imports the image as a new layer when there is none.
func (a *editorApp) dropImage(path string, x, y int) {
	if a.canvasEl != (ui.Element{}) && strings.ToLower(filepath.Ext(path)) != ".svg" {
		if lx, ly, inside := a.canvasEl.WindowToLocal(float32(x), float32(y)); inside {
			if e := a.cv.emptySlotAt(ble.Point{X: float64(lx), Y: float64(ly)}); e != nil {
				a.cv.showError(a.cv.fillPictureSlot(e, path))
				return
			}
		}
	}
	a.cv.ImportPath(path)
}

// choosePicture asks for an image file and fills the slot at path with it.
func (a *editorApp) choosePicture(path string) {
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("editorApp.choosePicture", "editor")
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Choose picture", Filters: []mygo.FileFilter{{Name: "Images", Extensions: imagestore.Extensions}}})
		if errors.Is(err, mygo.ErrCanceled) || err == nil && len(paths) == 0 {
			return
		}
		update(a.win, func() {
			if err != nil {
				a.cv.showError(err)
			} else if e := a.cv.FindPath(path); e != nil {
				a.cv.showError(a.cv.fillPictureSlot(e, paths[0]))
			}
		})
	}()
}
