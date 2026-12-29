package editor

// export_inspector.go: the inspector's Export section, which exports the
// selected layers, or the whole design with none, in a chosen format and scale.

import (
	"blueline/internal/atomicfile"
	"blueline/internal/ble"
	"blueline/internal/session"
	"fmt"
	"strconv"
	"strings"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
)

// Export choices: format labels with their file extensions, and scales.
var (
	exportFormatLabels = []string{"PNG", "JPEG", "WEBP", "PDF", "SVG"}
	exportExtensions   = map[string]string{"PNG": "png", "JPEG": "jpg", "WEBP": "webp", "PDF": "pdf", "SVG": "svg"}
	exportScaleLabels  = []string{"0.5x", "1x", "2x", "3x", "4x"}
)

func (a *editorApp) exportSection() {
	if a.exportFormat == "" {
		a.exportFormat, a.exportScale = "PNG", "2x"
	}
	o := sectionOptions{
		empty: func() bool { return !a.exportOpen },
		action: func() {
			ui.DynamicOn(live(func() bool { return a.exportOpen }), func(open bool) {
				icon, label := lucide.Plus(), "Add export"
				if open {
					icon, label = lucide.Minus(), "Remove export"
				}
				components.IconButton(icon, label, components.IconButtonCompact).Style(style.TextColor(palette.tertiary)).OnClick(func() {
					a.exportOpen = !open
					a.cv.sh.folded["Export"] = false
				})
			})
		},
	}
	a.sectionWith("Export", o, func() {
		format := bound(func() string { return a.exportFormat }, func(v string) { a.exportFormat = v })
		scale := bound(func() string { return a.exportScale }, func(v string) { a.exportScale = v })
		ui.Row().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
			ui.Select(format, exportFormatLabels).Key("export-format").Label("Format").Style(style.Grow(1), style.MinWidth(0))
			ui.Show(live(func() bool { return a.exportFormat != "SVG" }), func() {
				ui.Select(scale, exportScaleLabels).Key("export-scale").Label("Scale").Style(style.Width(84))
			})
		})
		components.Button("Export…", components.ButtonSecondary).Key("export-selection").Style(style.Width(style.Fill)).OnClick(func() {
			a.exportSelection(a.cv.SelectionNodes())
		})
	})
}

// exportLayer exports e, as the inspector's Export section would with e
// selected, in the format and scale last chosen there.
func (a *editorApp) exportLayer(e *ble.Expanded) {
	if a.exportFormat == "" {
		a.exportFormat, a.exportScale = "PNG", "2x"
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
	if len(sel) == 0 {
		def = session.SafeFileName(a.designName()) + "." + exportExtensions[format]
	}
	inBackground(s.runOnMain, "editorApp.exportSelection", func() func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: "Export " + format, DefaultPath: def})
		if err != nil || path == "" {
			reportError(err)
			return nil
		}
		return func() {
			write := s.exportSelected
			if len(sel) == 0 {
				write = s.exportDesign
			}
			if err := write(path, format, scale); err != nil {
				reportError(err)
			}
		}
	})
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

// exportDesign writes the whole design to path, with nothing selected.
func (s *canvas) exportDesign(path, format string, scale float64) error {
	return s.reportUnsupported(s.Export(path, exportExtensions[format], scale))
}

const svgDiffers = "Exported, but the SVG differs: "

// reportUnsupported shows what an SVG export does not hold as the canvas shows
// it, as a lossy import is shown, takes that message down after an export that
// holds everything, and passes err on.
func (s *canvas) reportUnsupported(unsupported []string, err error) error {
	switch {
	case err != nil:
	case len(unsupported) > 0:
		s.Status = svgDiffers + strings.Join(unsupported, "; ")
	case strings.HasPrefix(s.Status, svgDiffers):
		s.Status = ""
	}
	return err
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
		return s.reportUnsupported(nil, s.ExportSelectionPDF(path, scale))
	case len(layers) > 1:
		return s.reportUnsupported(s.ExportSelectionZip(path, ext, scale))
	}
	// The layer alone, as in a ZIP: not what its box covers on the canvas,
	// which for a nested layer includes the screen behind it.
	data, unsupported, err := s.LayerBytes(layers[0], ext, scale)
	if err != nil {
		return err
	}
	if err := atomicfile.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write export file: %w", err)
	}
	return s.reportUnsupported(unsupported, nil)
}
