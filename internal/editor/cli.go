package editor

// cli.go: headless CLI mode (CLI-01/02) — `penpoc <command>` drives the
// same document engine without opening windows. Commands: validate,
// info, export, render, serve-tools, mcp, agent, interactive.

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"penpoc/internal/errreport"
	"penpoc/internal/pen"
)

// RunCLI handles `penpoc <command> [flags]` headlessly. Returns
// (handled, exitCode): handled=false means launch the GUI.
func RunCLI(args []string) (bool, int) {
	if len(args) == 0 {
		return false, 0
	}
	switch args[0] {
	case "validate", "info", "export", "render", "serve-tools", "mcp", "agent", "interactive":
		// headless commands
	case "-h", "--help", "help":
		cliUsage()
		return true, 0
	case "-v", "--version", "version":
		fmt.Println("penpoc 0.1.0 (pen.dev parity PoC)")
		return true, 0
	default:
		if strings.HasPrefix(args[0], "-") {
			return false, 0 // GUI flag
		}
		return false, 0
	}

	cmd := args[0]
	rest := args[1:]
	switch cmd {
	case "serve-tools":
		return true, cliServeTools(rest)
	case "mcp":
		return true, cliMCP()
	case "agent":
		return true, cliAgent(rest)
	case "interactive":
		return true, cliInteractive(rest)
	}
	if len(rest) == 0 {
		fmt.Fprintf(os.Stderr, "%s: file required\n", cmd)
		return true, 2
	}
	path := rest[0]
	rest = rest[1:]

	d, err := loadDocFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", cmd, err)
		return true, 1
	}
	pen.TextMeasure = pen.EstimateMeasurer{}
	s := newSession(d)
	if cmd == "render" || cmd == "export" {
		s.loadMissingFonts()
	}
	s.refresh()

	switch cmd {
	case "validate":
		if err := d.Validate(); err != nil {
			fmt.Fprintln(os.Stderr, "invalid:", err)
			return true, 1
		}
		fmt.Println("valid")
	case "info":
		fmt.Printf("version=%s nodes=%d roots=%d variables=%d themes=%d\n",
			d.Version, d.NodeCount(), len(d.Children), len(d.Variables), len(d.Themes))
	case "render":
		out := flagVal(rest, "-o", "")
		if out == "" {
			out = filepath.Join(os.TempDir(), "render.png")
		}
		if err := s.ExportImage(out, 2); err != nil {
			errreport.Capture(err)
			fmt.Fprintln(os.Stderr, "render:", err)
			return true, 1
		}
		fmt.Println(out)
	case "export":
		out, err := cliExport(s, path, rest)
		if err != nil {
			errreport.Capture(err)
			fmt.Fprintln(os.Stderr, "export:", err)
			return true, 1
		}
		fmt.Println(out)
	}
	return true, 0
}

// cliExport runs `penpoc export <file> [flags]` and returns the written path.
//
//	-f png|jpg|jpeg|webp|pdf|svg|html  format (default: from -o, else png)
//	-o path                            output (a .zip path bundles one file per layer)
//	--scale n                          raster scale (default 2; also --export-scale)
//	--node id[,id...]                  export these layers instead of the whole design
//	--slides                           export the top-level frames as slides
//	--html-mode plain|tailwind|react|react-tailwind  html: plain CSS (default), Tailwind v4 utilities, or TSX components (written as .tsx)
//	--assets embed|files               html: images as data URIs (default) or copied to assets/
//	--scaffold single|project          html: one file (default) or a folder with index.html, styles.css, assets/
//	--for-agents                       write each top-level frame as a PNG plus manifest.json (layers, notes, open comments)
//	--out-dir dir                      --for-agents folder (default: <file>-export beside the file)
func cliExport(s *session, path string, args []string) (string, error) {
	if hasFlag(args, "--for-agents") {
		return cliExportForAgents(s, path, args)
	}
	format := strings.ToLower(flagVal(args, "-f", flagVal(args, "--export-type", "")))
	out := flagVal(args, "-o", "")
	slides := hasFlag(args, "--slides")
	scale := 2.0
	if v := flagVal(args, "--scale", flagVal(args, "--export-scale", "")); v != "" {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || f <= 0 {
			return "", fmt.Errorf("invalid scale %q", v)
		}
		scale = f
	}
	html := htmlOptions{
		Mode:     strings.ToLower(flagVal(args, "--html-mode", "")),
		Assets:   strings.ToLower(flagVal(args, "--assets", "")),
		Scaffold: strings.ToLower(flagVal(args, "--scaffold", "")),
	}
	bundle := strings.EqualFold(filepath.Ext(out), ".zip")
	if format == "" && out != "" && !bundle {
		format = strings.TrimPrefix(strings.ToLower(filepath.Ext(out)), ".")
	}
	if format == "" {
		format = "png"
		if slides && !bundle {
			format = "pdf"
		}
	}
	if format != "html" && (html != htmlOptions{}) {
		return "", fmt.Errorf("--html-mode, --assets and --scaffold apply to html export only")
	}
	if out == "" {
		out = strings.TrimSuffix(path, filepath.Ext(path)) + "." + format
		if format == "html" && isReactMode(html.Mode) {
			out = strings.TrimSuffix(path, filepath.Ext(path)) + ".tsx"
		}
		if format == "html" && html.Scaffold == scaffoldProject {
			out = strings.TrimSuffix(path, filepath.Ext(path)) + "-html"
		}
	}

	if ids := flagVal(args, "--node", ""); ids != "" {
		if slides {
			return "", fmt.Errorf("--node and --slides cannot be combined")
		}
		if err := s.selectByID(strings.Split(ids, ",")); err != nil {
			return "", err
		}
	}
	var err error
	switch {
	case slides && bundle:
		err = s.ExportSlides(out, scale)
	case slides && format == "pdf":
		err = s.ExportSlidesPDF(out, scale)
	case slides:
		err = fmt.Errorf("slides export as pdf or a .zip of PNGs, not %q", format)
	case bundle && format == "pdf":
		err = fmt.Errorf("a .zip holds png, jpg, webp or svg files; use a .pdf output for pages")
	case bundle:
		err = s.ExportSelectionZip(out, format, scale)
	case format == "pdf" && len(s.sel) > 0:
		err = s.ExportSelectionPDF(out, scale)
	case format == "png", format == "jpg", format == "jpeg", format == "webp", format == "pdf":
		err = s.exportImageAs(out, format, scale)
	case format == "svg":
		err = s.ExportSVG(out)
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
	return out, nil
}

// selectByID selects the layers with these ids (a node id or a path of ids
// from the top level), in the order given.
func (s *session) selectByID(ids []string) error {
	s.sel = nil
	for _, id := range ids {
		id = strings.TrimSpace(id)
		path := ""
		var find func(list []*pen.Expanded, prefix string)
		find = func(list []*pen.Expanded, prefix string) {
			for _, e := range list {
				p := prefix + e.Node.ID
				if path == "" && (p == id || e.Node.ID == id) {
					path = p
				}
				find(e.Children, p+"/")
			}
		}
		find(s.roots, "")
		if path == "" {
			return fmt.Errorf("no layer %q", id)
		}
		s.sel = append(s.sel, path)
	}
	return nil
}

func hasFlag(args []string, name string) bool {
	for _, a := range args {
		if a == name {
			return true
		}
	}
	return false
}

func flagVal(args []string, name, def string) string {
	for i, a := range args {
		if a == name && i+1 < len(args) {
			return args[i+1]
		}
	}
	return def
}

// loadDocFile opens a .pen file for headless use.
func loadDocFile(path string) (*pen.Document, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	abs, _ := filepath.Abs(filepath.Dir(path))
	return pen.Parse(f, abs)
}

// cliServeTools runs the MCP tool socket against one document,
// headlessly (external clients edit the file through tools).
func cliServeTools(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "serve-tools: file required")
		return 2
	}
	h, err := headlessToolHost(args[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, "serve-tools:", err)
		return 1
	}
	sock := filepath.Join(os.TempDir(), "penpoc-tools.sock")
	ln, err := serveToolSocket(h, sock)
	if err != nil {
		fmt.Fprintln(os.Stderr, "serve-tools:", err)
		return 1
	}
	defer ln.Close()
	fmt.Println("listening", sock)
	select {}
}

// headlessToolHost opens one document as a tool host whose save writes
// the file directly.
func headlessToolHost(path string) (*toolHost, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	h := newHeadlessHost(nil)
	if _, err := h.openHeadless(abs); err != nil {
		return nil, err
	}
	return h, nil
}

func cliUsage() {
	fmt.Println(`penpoc — native pen.dev editor PoC

GUI:   penpoc [file.pen]
HEADLESS:
  penpoc validate <file.pen>          check schema+refs
  penpoc info <file.pen>              document stats
  penpoc render <file.pen> -o out.png rasterize document
  penpoc export <file.pen> -f png|jpg|webp|pdf|svg|html -o out [--scale n]
  penpoc export <file.pen> -f html -o out.html [--html-mode plain|tailwind|react|react-tailwind] [--assets embed|files] [--scaffold single|project]
  penpoc export <file.pen> --node a,b -o layers.zip [-f webp]   one file per layer
  penpoc export <file.pen> --node a,b -f pdf -o pages.pdf        one page per layer
  penpoc export <file.pen> --slides -o slides.pdf                one page per frame
  penpoc agent -o out.pen -p "prompt" [-i in.pen] [-f file]... [--export file --export-type png|jpeg|webp|pdf|svg] [--export-scale n]
                                      run a local agent on a design; flags: --agent --model --effort --force
  penpoc agent --list-agents | --list-models [--agent name]
  penpoc interactive -i <file.pen>    call tools by name from a line-based shell
  penpoc serve-tools <file.pen>       MCP tool socket
  penpoc mcp                          stdio MCP server for the running app`)
}

// cliExportForAgents runs `penpoc export <file> --for-agents [--out-dir dir] [--scale n]`
// and returns the manifest path.
func cliExportForAgents(s *session, path string, args []string) (string, error) {
	for _, flag := range []string{"-f", "--export-type", "-o", "--node", "--slides", "--html-mode", "--assets", "--scaffold"} {
		if hasFlag(args, flag) {
			return "", fmt.Errorf("--for-agents cannot be combined with %s", flag)
		}
	}
	scale := 2.0
	if v := flagVal(args, "--scale", flagVal(args, "--export-scale", "")); v != "" {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || f <= 0 {
			return "", fmt.Errorf("invalid scale %q", v)
		}
		scale = f
	}
	dir := flagVal(args, "--out-dir", defaultAgentExportDir(path))
	if _, err := s.exportForAgents(path, dir, scale); err != nil {
		return "", err
	}
	return filepath.Join(dir, agentManifestName), nil
}
