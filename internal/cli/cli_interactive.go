package cli

// cli_interactive.go: `blueline-cli interactive` and `blueline-cli exec` call the
// agent tools by hand on one design, with no one to approve requests.

import (
	"blueline/internal/agent"
	"blueline/internal/ble"
	"blueline/internal/toolhost"
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

const interactiveHelp = `Call a tool as: <tool> [json payload], for example:
  read_skill
  execute {"input":"return doc.tree()"}
read_skill lists the reference files; read_skill {"path":"execute.md"} has the doc API of execute. A tool that takes a
filePath uses this shell's design when the payload has none.
Other commands: tools (list tool names), help, exit.
Changes stay in memory until you call save.`

// openHeadless opens the design at in with the tools an agent has and no one
// to approve requests. It returns the host and the design's canonical path.
func openHeadless(in string) (*toolhost.Host, string, error) {
	path, err := filepath.Abs(in)
	if err != nil {
		return nil, "", fmt.Errorf("resolve %s: %w", in, err)
	}
	path = ble.CanonicalDocumentPath(path)
	project, _ := projectOfDesign(path)
	h := toolhost.NewHeadlessHost(project, toolhost.DenyPermission(func(p agent.Permission) {
		fmt.Fprintf(os.Stderr, "denied: %s; there is no one to ask\n", describeRequest(p))
	}))
	if _, err := h.OpenHeadless(path); err != nil {
		return nil, "", err
	}
	return h, path, nil
}

func newInteractiveCmd() *cobra.Command {
	var in string
	cmd := &cobra.Command{
		Use:   "interactive -i <file.ble>",
		Short: "Call design tools by name from a line-based shell",
		Long: `Reads one tool call per line from stdin and prints each result. It uses the
tools an agent has, on one design opened from a file. read_skill lists the
reference files, and read_skill {"path":"execute.md"} has the doc API of execute.`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			h, path, err := openHeadless(in)
			if err != nil {
				return exit(fail(exitFailed, "%v", err))
			}
			fmt.Fprintf(os.Stderr, "opened %s; type help for commands\n", path)
			interactiveLoop(h, path, os.Stdin, os.Stdout, os.Stderr)
			if h.Dirty() {
				fmt.Fprintln(os.Stderr, "unsaved changes were discarded; call save to keep changes")
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&in, "in", "i", "", "design to open")
	_ = cmd.MarkFlagRequired("in")
	return cmd
}

func newExecCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "exec <file.ble> <script.js|script.ts|->",
		Short: "Run a script on a design and save it",
		Long: `Runs the script as one execute snippet on the design, with the same doc API,
and saves the design when the snippet changes it. Use - to read the script from
stdin.`,
		Args: cobra.ExactArgs(2),
		RunE: func(_ *cobra.Command, args []string) error {
			return exit(runExec(args[0], args[1]))
		},
	}
}

// runExec runs one execute snippet against the design, saved when it changes
// the design.
func runExec(design, script string) int {
	failed := func(err error) int {
		fmt.Fprintln(os.Stderr, "exec:", err)
		return exitFailed
	}
	var snippet []byte
	var err error
	if script == "-" {
		snippet, err = io.ReadAll(os.Stdin)
	} else {
		snippet, err = os.ReadFile(script)
	}
	if err != nil {
		return failed(err)
	}
	h, path, err := openHeadless(design)
	if err != nil {
		return failed(err)
	}
	payload, err := json.Marshal(map[string]string{"filePath": path, "input": string(snippet)})
	if err != nil {
		return failed(err)
	}
	result, err := h.Call("execute", payload)
	if err != nil {
		// The editId retry the error offers lives only as long as this process.
		if snippetErr, ok := errors.AsType[*toolhost.SnippetError](err); ok {
			err = snippetErr.Err
		}
		return failed(fmt.Errorf("%w\nnothing was saved", err))
	}
	if err := h.SaveChanged(); err != nil {
		return failed(err)
	}
	text, err := formatToolResult(result)
	if err != nil {
		return failed(err)
	}
	fmt.Println(text)
	return 0
}

func interactiveLoop(h *toolhost.Host, design string, in io.Reader, out, errOut io.Writer) {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		name, payload, _ := strings.Cut(line, " ")
		payload = strings.TrimSpace(payload)
		switch name {
		case "":
			continue
		case "exit", "quit":
			return
		case "help":
			fmt.Fprintln(out, interactiveHelp)
			continue
		case "tools":
			for _, tool := range h.ToolNames() {
				fmt.Fprintln(out, tool)
			}
			continue
		}
		if payload == "" {
			payload = "{}"
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(payload), &fields); err != nil {
			fmt.Fprintf(errOut, "%s: the payload is not a JSON object\n", name)
			continue
		}
		if fields == nil {
			fields = map[string]json.RawMessage{}
		}
		if _, ok := fields["filePath"]; !ok && toolhost.TakesFilePath(name) {
			fields["filePath"], _ = json.Marshal(design)
		}
		raw, _ := json.Marshal(fields)
		result, err := h.Call(name, raw)
		if err != nil {
			fmt.Fprintf(errOut, "%s: %v\n", name, err)
			continue
		}
		text, err := formatToolResult(result)
		if err != nil {
			fmt.Fprintf(errOut, "%s: %v\n", name, err)
			continue
		}
		fmt.Fprintln(out, text)
	}
}

// formatToolResult renders a result as one line: text as it is, anything else
// as JSON. An image is written to a temporary file, which the line names as
// "image" beside the image's details.
func formatToolResult(result any) (string, error) {
	switch r := result.(type) {
	case string:
		return r, nil
	case *toolhost.ImageResult:
		exts, _ := mime.ExtensionsByType(r.MimeType)
		pattern := "blueline-*"
		if len(exts) > 0 {
			pattern += exts[0]
		}
		f, err := os.CreateTemp("", pattern)
		if err != nil {
			return "", fmt.Errorf("save image: %w", err)
		}
		_, err = f.Write(r.Data)
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return "", fmt.Errorf("save image: %w", err)
		}
		info := maps.Clone(r.Info)
		if info == nil {
			info = map[string]any{}
		}
		info["image"] = f.Name()
		result = info
	}
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(result); err != nil {
		return "", fmt.Errorf("encode result: %w", err)
	}
	return strings.TrimSuffix(b.String(), "\n"), nil
}
