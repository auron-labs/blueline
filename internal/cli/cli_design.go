package cli

// cli_design.go: the commands that load one design file and inspect or render
// it: validate, info, render and export.

import (
	"blueline/internal/cliexit"
	"blueline/internal/designfile"
	"blueline/internal/markup"
	"blueline/internal/session"
	"blueline/internal/toolhost"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const defaultExportScale = 2.0

func newValidateCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "validate <file.ble>",
		Short: "Check a design's schema and references",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			d, err := designfile.Load(args[0])
			if err != nil {
				return cliexit.Fail(cmd.Name(), err)
			}
			if err := d.Validate(); err != nil {
				fmt.Fprintln(os.Stderr, "invalid:", err)
				return cliexit.StatusError(cliexit.Failed)
			}
			fmt.Println("valid")
			return nil
		},
	}
}

func newInfoCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "info <file.ble>",
		Short: "Print a design's statistics",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			d, err := designfile.Load(args[0])
			if err != nil {
				return cliexit.Fail(cmd.Name(), err)
			}
			fmt.Printf("version=%s nodes=%d roots=%d variables=%d themes=%d\n",
				d.Version, d.NodeCount(), len(d.Children), len(d.Variables), len(d.Themes))
			return nil
		},
	}
}

func newRenderCmd() *cobra.Command {
	var out string
	cmd := &cobra.Command{
		Use:   "render <file.ble> [-o out.png]",
		Short: "Render a design to a PNG image",
		Long:  "Renders the design to a PNG at 2x and prints the path. Without -o the image is written to the temporary folder.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := session.Load(args[0])
			if err != nil {
				return cliexit.Fail(cmd.Name(), err)
			}
			if out == "" {
				out = filepath.Join(os.TempDir(), "render.png")
			}
			unsupported, err := s.ExportFile(out, defaultExportScale)
			if err != nil {
				return cliexit.Fail(cmd.Name(), err)
			}
			warnUnsupported(unsupported)
			fmt.Println(out)
			return nil
		},
	}
	cmd.Flags().StringVarP(&out, "out", "o", "", "output image (default: render.png in the temporary folder)")
	return cmd
}

// screenView is the session to export: s, or with --breakpoint or --width a
// view of the screen holding the one --node layer at that size.
func screenView(s *session.Session, nodes []string, breakpoint string, width float64) (*session.Session, error) {
	if len(nodes) != 1 {
		return nil, errors.New("--breakpoint and --width need --node naming one screen, or one layer in it")
	}
	view, err := s.ViewAt(nodes[0], breakpoint, width)
	if err != nil {
		return nil, err
	}
	view.LoadMissingFonts()
	view.LoadMissingIconifyIcons()
	return view, nil
}

// exportOptions are the settings of one design export.
type exportOptions struct {
	format string // png, jpg, jpeg, webp, pdf, svg or html; empty picks one from out
	out    string // output path; a .zip path bundles one file per layer
	scale  float64
	slides bool
	nodes  []string
	html   markup.Options
}

func newExportCmd() *cobra.Command {
	var (
		opts      exportOptions
		forAgents bool
		all       bool
		outDir    string
		bp        string
		width     float64
	)
	cmd := &cobra.Command{
		Use:   "export <file.ble> [flags]",
		Short: "Export a design to an image, PDF, SVG or HTML",
		Long: `Exports the design. The format comes from -f, else from the output file's
extension, else it is png. A .zip output with --node writes one file per layer;
with -f pdf, --node writes one page per layer. --slides writes one PDF page per
frame. --breakpoint shows the screen named by --node at that breakpoint's preview
size, and --width shows it that wide, with the breakpoints that apply there.
--for-agents writes each top-level frame as a PNG plus a manifest.json
listing its layers, notes and open comments; with --all it does so for every
design in the file's project, each into <out-dir>/<design-name>/.`,
		Example: `  blueline-cli export design.ble -f png -o out.png --scale 2
  blueline-cli export design.ble -f html -o out.html --html-mode tailwind
  blueline-cli export design.ble --node a,b -o layers.zip -f webp
  blueline-cli export design.ble --slides -o slides.pdf
  blueline-cli export design.ble --node dashboard --breakpoint mobile -o mobile.png
  blueline-cli export design.ble --node dashboard --width 900 -o narrow.png
  blueline-cli export design.ble --for-agents --out-dir frames
  blueline-cli export design.ble --for-agents --all --out-dir frames`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if all && !forAgents {
				return errors.New("--all applies to --for-agents only")
			}
			if all {
				out, err := toolhost.ExportProjectForAgents(args[0], outDir, opts.scale)
				if err != nil {
					return cliexit.Fail(cmd.Name(), err)
				}
				fmt.Println(out)
				return nil
			}
			s, err := session.Load(args[0])
			if err != nil {
				return cliexit.Fail(cmd.Name(), err)
			}
			if sized := cmd.Flags().Changed("width"); sized || bp != "" {
				if sized && width <= 0 {
					return cliexit.Fail(cmd.Name(), fmt.Errorf("invalid width %v", width))
				}
				if s, err = screenView(s, opts.nodes, bp, width); err != nil {
					return cliexit.Fail(cmd.Name(), err)
				}
			}
			var out string
			switch {
			case opts.scale <= 0:
				err = fmt.Errorf("invalid scale %v", opts.scale)
			case forAgents:
				out, err = toolhost.ExportForAgents(s, args[0], outDir, opts.scale)
			default:
				out, err = runExport(s, args[0], opts)
			}
			if err != nil {
				return cliexit.Fail(cmd.Name(), err)
			}
			fmt.Println(out)
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVarP(&opts.format, "export-type", "f", "", "format: png, jpg, webp, pdf, svg or html")
	f.StringVarP(&opts.out, "out", "o", "", "output path (default: beside the design)")
	f.Float64Var(&opts.scale, "scale", defaultExportScale, "raster scale")
	f.StringSliceVar(&opts.nodes, "node", nil, "export these layer ids instead of the whole design")
	f.BoolVar(&opts.slides, "slides", false, "export the top-level frames as slides")
	f.StringVar(&bp, "breakpoint", "", "show the --node screen at this breakpoint's preview size")
	f.Float64Var(&width, "width", 0, "show the --node screen this wide")
	f.StringVar(&opts.html.Mode, "html-mode", "", "html: plain (default), tailwind, react or react-tailwind")
	f.StringVar(&opts.html.Assets, "assets", "", "html: embed images (default) or copy them to files")
	f.StringVar(&opts.html.Scaffold, "scaffold", "", "html: single file (default) or a project folder")
	f.BoolVar(&forAgents, "for-agents", false, "write each top-level frame as a PNG plus manifest.json")
	f.BoolVar(&all, "all", false, "with --for-agents, export every design in the project")
	f.StringVar(&outDir, "out-dir", "", "--for-agents folder (default: <file>-export beside the file; with --all, blueline-export in the project)")
	f.SetNormalizeFunc(func(_ *pflag.FlagSet, name string) pflag.NormalizedName {
		if name == "export-scale" {
			name = "scale"
		}
		return pflag.NormalizedName(name)
	})
	cmd.MarkFlagsMutuallyExclusive("node", "slides")
	cmd.MarkFlagsMutuallyExclusive("breakpoint", "width")
	for _, other := range []string{"export-type", "out", "node", "slides", "html-mode", "assets", "scaffold", "breakpoint", "width"} {
		cmd.MarkFlagsMutuallyExclusive("for-agents", other)
	}
	return cmd
}

func runExport(s *session.Session, path string, opts exportOptions) (string, error) {
	if opts.scale <= 0 {
		return "", fmt.Errorf("invalid scale %v", opts.scale)
	}
	format, out := strings.ToLower(opts.format), opts.out
	scale, slides := opts.scale, opts.slides
	html := markup.Options{
		Mode:     strings.ToLower(opts.html.Mode),
		Assets:   strings.ToLower(opts.html.Assets),
		Scaffold: strings.ToLower(opts.html.Scaffold),
	}
	bundle := strings.EqualFold(filepath.Ext(out), ".zip")
	if format == "" && out != "" && !bundle {
		format = session.FormatOf(out)
	}
	if format == "" {
		format = "png"
		if slides && !bundle {
			format = "pdf"
		}
	}
	if format != "html" && (html != markup.Options{}) {
		return "", errors.New("--html-mode, --assets and --scaffold apply to html export only")
	}
	if out == "" {
		out = strings.TrimSuffix(path, filepath.Ext(path)) + "." + format
		if format == "html" && markup.IsReactMode(html.Mode) {
			out = strings.TrimSuffix(path, filepath.Ext(path)) + ".tsx"
		}
		if format == "html" && html.Scaffold == markup.ScaffoldProject {
			out = strings.TrimSuffix(path, filepath.Ext(path)) + "-html"
		}
	}

	if len(opts.nodes) > 0 {
		if err := s.SelectByID(opts.nodes); err != nil {
			return "", err
		}
	}
	var err error
	var unsupported []string
	switch {
	case slides && bundle:
		err = s.ExportSlides(out, scale)
	case slides && format == "pdf":
		err = s.ExportSlidesPDF(out, scale)
	case slides:
		err = fmt.Errorf("slides export as pdf or a .zip of PNGs, not %q", format)
	case bundle && format == "pdf":
		err = errors.New("a .zip holds png, jpg, webp or svg files; use a .pdf output for pages")
	case bundle:
		unsupported, err = s.ExportSelectionZip(out, format, scale)
	case format == "pdf" && len(s.Sel) > 0:
		err = s.ExportSelectionPDF(out, scale)
	case format == "png", format == "jpg", format == "jpeg", format == "webp", format == "pdf", format == "svg":
		unsupported, err = s.Export(out, format, scale)
	case format == "html":
		var warnings []string
		warnings, err = s.ExportHTMLAs(out, html)
		for _, w := range warnings {
			fmt.Fprintln(os.Stderr, "warning:", w)
		}
	default:
		err = fmt.Errorf("unsupported format %q", format)
	}
	if err != nil {
		return "", err
	}
	warnUnsupported(unsupported)
	return out, nil
}

// warnUnsupported says on standard error what an SVG export does not hold as
// the canvas shows it.
func warnUnsupported(unsupported []string) {
	if len(unsupported) > 0 {
		fmt.Fprintln(os.Stderr, "warning: the SVG differs from the design:", strings.Join(unsupported, "; "))
	}
}
