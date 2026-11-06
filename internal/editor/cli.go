package editor

// cli.go: headless CLI mode (CLI-01/02) — `penpoc <command>` drives the
// same document engine without opening windows. Commands: validate,
// info, export, render, serve-tools, mcp.

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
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
	case "validate", "info", "export", "render", "serve-tools", "mcp":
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
		format := flagVal(rest, "-f", "")
		out := flagVal(rest, "-o", "")
		if format == "" && out != "" {
			format = strings.TrimPrefix(filepath.Ext(out), ".")
		}
		if format == "" {
			format = "png"
		}
		if out == "" {
			base := strings.TrimSuffix(path, filepath.Ext(path))
			out = base + "." + format
		}
		if err := cliExport(s, out, format); err != nil {
			fmt.Fprintln(os.Stderr, "export:", err)
			return true, 1
		}
		fmt.Println(out)
	}
	return true, 0
}

func cliExport(s *session, out, format string) error {
	var err error
	switch strings.ToLower(format) {
	case "png", "jpg", "jpeg":
		err = s.ExportImage(out, 2)
	case "svg":
		err = s.ExportSVG(out)
	case "html":
		err = s.ExportHTML(out)
	default:
		return fmt.Errorf("unsupported format %q", format)
	}
	errreport.Capture(err)
	return err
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
	d, err := loadDocFile(path)
	if err != nil {
		return nil, err
	}
	abs, _ := filepath.Abs(path)
	pen.TextMeasure = pen.EstimateMeasurer{}
	s := newSession(d)
	s.refresh()
	s.save = func() error {
		var buf bytes.Buffer
		if err := d.Write(&buf); err != nil {
			return err
		}
		if err := os.WriteFile(abs, buf.Bytes(), 0o644); err != nil {
			return err
		}
		s.ws.Dirty = false
		return nil
	}
	return &toolHost{sessions: map[string]*session{abs: s}}, nil
}

func cliUsage() {
	fmt.Println(`penpoc — native pen.dev editor PoC

GUI:   penpoc [file.pen]
HEADLESS:
  penpoc validate <file.pen>          check schema+refs
  penpoc info <file.pen>              document stats
  penpoc render <file.pen> -o out.png rasterize document
  penpoc export <file.pen> -f svg -o out.svg
  penpoc serve-tools <file.pen>       MCP tool socket
  penpoc mcp                          stdio MCP server for the running app`)
}
