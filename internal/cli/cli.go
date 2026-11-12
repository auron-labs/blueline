// Package cli implements maquette-cli, the headless command line that drives
// the same document engine as the editor without opening windows. Commands:
// validate, info, export, render, import, serve-tools, mcp, agent, exec,
// interactive.
package cli

import (
	"errors"
	"fmt"
	"io"
	"maquette/internal/buildinfo"
	"maquette/internal/errreport"
	"maquette/internal/markup"
	"maquette/internal/projects"
	"maquette/internal/session"
	"maquette/internal/tools"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Run handles `maquette-cli <command> [flags]` and returns the exit code.
// No arguments prints the help text; an unknown command or flag exits 2.
func Run(args []string) int {
	if len(args) == 0 {
		cliUsage(os.Stdout)
		return 0
	}
	switch args[0] {
	case "validate", "info", "export", "render", "serve-tools", "mcp", "agent", "exec", "interactive", "import":
	case "-h", "--help", "help":
		cliUsage(os.Stdout)
		return 0
	case "-v", "--version", "version":
		fmt.Println("maquette-cli " + buildinfo.String())
		return 0
	default:
		fmt.Fprintf(os.Stderr, "maquette-cli: unknown command %q\n", args[0])
		cliUsage(os.Stderr)
		return 2
	}

	cmd := args[0]
	rest := args[1:]
	switch cmd {
	case "serve-tools":
		return cliServeTools(rest)
	case "mcp":
		return cliMCP()
	case "agent":
		return cliAgent(rest)
	case "exec":
		return cliExec(rest)
	case "interactive":
		return cliInteractive(rest)
	case "import":
		return cliImport(rest)
	}
	if len(rest) == 0 {
		fmt.Fprintf(os.Stderr, "%s: file required\n", cmd)
		return 2
	}
	path := rest[0]
	rest = rest[1:]

	d, err := tools.LoadDesign(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", cmd, err)
		return 1
	}
	s := session.New(d)
	if cmd == "render" || cmd == "export" {
		s.LoadMissingFonts()
	}

	switch cmd {
	case "validate":
		if err := d.Validate(); err != nil {
			fmt.Fprintln(os.Stderr, "invalid:", err)
			return 1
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
			return 1
		}
		fmt.Println(out)
	case "export":
		out, err := cliExport(s, path, rest)
		if err != nil {
			errreport.Capture(err)
			fmt.Fprintln(os.Stderr, "export:", err)
			return 1
		}
		fmt.Println(out)
	}
	return 0
}

// cliImport runs `maquette-cli import <file> [--project dir]` and prints the
// design it created in the project.
func cliImport(args []string) int {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		fmt.Fprintln(os.Stderr, "import: file required")
		return 2
	}
	path, err := projects.ImportDesign(projects.Project{Path: flagVal(args[1:], "--project", ".")}, args[0])
	if err != nil {
		errreport.Capture(err)
		fmt.Fprintln(os.Stderr, "import:", err)
		return 1
	}
	fmt.Println(path)
	return 0
}

// cliExport runs `maquette-cli export <file> [flags]` and returns the written path.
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
func cliExport(s *session.Session, path string, args []string) (string, error) {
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
	html := markup.Options{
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

	if ids := flagVal(args, "--node", ""); ids != "" {
		if slides {
			return "", errors.New("--node and --slides cannot be combined")
		}
		if err := s.SelectByID(strings.Split(ids, ",")); err != nil {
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
		err = errors.New("a .zip holds png, jpg, webp or svg files; use a .pdf output for pages")
	case bundle:
		err = s.ExportSelectionZip(out, format, scale)
	case format == "pdf" && len(s.Sel) > 0:
		err = s.ExportSelectionPDF(out, scale)
	case format == "png", format == "jpg", format == "jpeg", format == "webp", format == "pdf":
		err = s.ExportImageAs(out, format, scale)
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

func cliMCP() int {
	if err := tools.ServeMCP(); err != nil {
		fmt.Fprintln(os.Stderr, "mcp:", err)
		return 1
	}
	return 0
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
	sock := filepath.Join(os.TempDir(), "maquette-tools.sock")
	if _, err := tools.ServeSocket(h, sock); err != nil {
		fmt.Fprintln(os.Stderr, "serve-tools:", err)
		return 1
	}
	fmt.Println("listening", sock)
	select {}
}

// headlessToolHost opens one document as a tool host whose save writes
// the file directly.
func headlessToolHost(path string) (*tools.Host, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve %s: %w", path, err)
	}
	h := tools.NewHeadlessHost(nil, tools.RefuseToAsk)
	if _, err := h.OpenHeadless(abs); err != nil {
		return nil, err
	}
	return h, nil
}

func cliUsage(w io.Writer) {
	fmt.Fprintln(w, `maquette-cli — headless design editor commands

USAGE:
  maquette-cli validate <file.mqt>          check schema+refs
  maquette-cli info <file.mqt>              document stats
  maquette-cli render <file.mqt> -o out.png rasterize document
  maquette-cli export <file.mqt> -f png|jpg|webp|pdf|svg|html -o out [--scale n]
  maquette-cli export <file.mqt> -f html -o out.html [--html-mode plain|tailwind|react|react-tailwind] [--assets embed|files] [--scaffold single|project]
  maquette-cli export <file.mqt> --node a,b -o layers.zip [-f webp]   one file per layer
  maquette-cli export <file.mqt> --node a,b -f pdf -o pages.pdf        one page per layer
  maquette-cli export <file.mqt> --slides -o slides.pdf                one page per frame
  maquette-cli export <file.mqt> --for-agents [--out-dir dir] [--scale n]  frame PNGs plus manifest.json
  maquette-cli import <file.pen> [--project dir]   import a pen.dev design (or .mqt) into the project's .maquette folder (default: current directory)
  maquette-cli agent -o out.mqt -p "prompt" [-i in.mqt] [-f file]... [--export file --export-type png|jpeg|webp|pdf|svg|html] [--export-scale n]
                                      run a local agent on a design; flags: --agent --model --effort --force
  maquette-cli agent --list-agents | --list-models [--agent name]
  maquette-cli exec <file.mqt> <script.js|->  run an execute snippet on the design and save it
  maquette-cli interactive -i <file.mqt>    call tools by name from a line-based shell;
                                      read_skill there explains the tools and execute's doc API
  maquette-cli serve-tools <file.mqt>       MCP tool socket
  maquette-cli mcp                          stdio MCP server for the running app`)
}

// cliExportForAgents runs `maquette-cli export <file> --for-agents [--out-dir dir] [--scale n]`
// and returns the manifest path.
func cliExportForAgents(s *session.Session, path string, args []string) (string, error) {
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
	return tools.ExportForAgents(s, path, flagVal(args, "--out-dir", ""), scale)
}
