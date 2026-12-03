package editor

// export_inspector.go: the inspector's Export section, which exports the
// selected layers in a chosen format and scale.

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/auron-labs/mygo-framework/v2/errorreport"
	"github.com/auron-labs/mygo-framework/v2/onevra/components"
)

// Export choices: format labels with their file extensions, and scales.
var (
	exportFormatLabels = []string{"PNG", "JPEG", "WEBP", "PDF", "SVG"}
	exportExtensions   = map[string]string{"PNG": "png", "JPEG": "jpg", "WEBP": "webp", "PDF": "pdf", "SVG": "svg"}
	exportScaleLabels  = []string{"0.5x", "1x", "2x", "3x", "4x"}
)

func (a *editorApp) exportSection(c *ui.Context, sel []*ble.Expanded) {
	if a.exportFormat == "" {
		a.exportFormat, a.exportScale = "PNG", "2x"
	}
	inspectorSection(c, "Export", func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Select(c.Key("export-format"), &a.exportFormat, exportFormatLabels).Label("Format").Grow(1).MinWidth(0)
			if a.exportFormat != "SVG" {
				ui.Select(c.Key("export-scale"), &a.exportScale, exportScaleLabels).Label("Scale").Width(84)
			}
		})
		components.Button(c.Key("export-selection"), "Export…", components.ButtonSecondary).FillWidth().OnClick(func() {
			a.exportSelection(sel)
		})
	})
}

// exportLayer exports e, as the inspector's Export section would with e
// selected, in the format and scale last chosen there.
func (a *editorApp) exportLayer(e *ble.Expanded) {
	if a.exportFormat == "" {
		a.exportFormat, a.exportScale = "PNG", "2x"
	}
	if a.onExportLayer != nil {
		a.onExportLayer(e)
		return
	}
	a.exportSelection([]*ble.Expanded{e})
}

// exportSelection asks where to save the selection and exports it. The
// dialog waits off the UI thread; the export runs on it because it reads the
// session.
func (a *editorApp) exportSelection(sel []*ble.Expanded) {
	s := a.cv
	format, scale := a.exportFormat, exportScaleValue(a.exportScale)
	def := exportFileName(sel, format)
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("editorApp.exportSelection", "editor")
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: "Export " + format, DefaultPath: def})
		if err != nil || path == "" {
			return
		}
		a.win.Update(func() {
			if err := s.exportSelected(path, format, scale); err != nil {
				reportError(err)
			}
		})
	}()
}

func exportScaleValue(label string) float64 {
	v, _ := strconv.ParseFloat(strings.TrimSuffix(label, "x"), 64)
	return v
}

// exportFileName is the suggested file name: the layer's name, or "export"
// (zipped unless the format is PDF) for several layers.
func exportFileName(sel []*ble.Expanded, format string) string {
	ext := exportExtensions[format]
	switch {
	case len(sel) == 1:
		return session.SafeFileName(sel[0].Name()) + "." + ext
	case ext == "pdf":
		return "export.pdf"
	}
	return "export.zip"
}

// exportSelected writes the selection to path: one file for a single layer,
// and for several a ZIP with a file per layer (PDF: one page per layer).
func (s *canvas) exportSelected(path, format string, scale float64) error {
	ext := exportExtensions[format]
	layers, err := s.SelectedLayers()
	if err != nil {
		return err
	}
	switch {
	case ext == "pdf":
		return s.ExportSelectionPDF(path, scale)
	case len(layers) > 1:
		return s.ExportSelectionZip(path, ext, scale)
	}
	// The layer alone, as in a ZIP: not what its box covers on the canvas,
	// which for a nested layer includes the screen behind it.
	data, err := s.LayerBytes(layers[0], ext, scale)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil { //nolint:gosec // G306: exported files are meant to be user-readable
		return fmt.Errorf("write export file: %w", err)
	}
	return nil
}
