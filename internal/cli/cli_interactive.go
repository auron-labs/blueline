package cli

// cli_interactive.go: `blueline-cli interactive` and `blueline-cli exec` call the
// agent tools by hand on one design, with no one to approve requests.

import (
	"blueline/internal/agent"
	"blueline/internal/cliexit"
	"blueline/internal/daemon"
	"blueline/internal/designfile"
	"blueline/internal/docpath"
	"blueline/internal/implementation"
	"blueline/internal/toolbus"
	"blueline/internal/toolhost"
	"blueline/internal/toolspec"
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"mime"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"
)

const interactiveHelp = `Call a tool as: <tool> [json payload], for example:
  read_skill
  execute {"input":"return doc.tree()"}
read_skill lists the reference files; read_skill {"path":"execute.md"} has the doc API of execute. A tool that takes a
filePath uses this shell's design when the payload has none.
Other commands: tools (list tool names), help, exit.
Call save to write changes to the file. For a design in a project, unsaved changes
stay in the Blueline app or background process and are saved when it leaves.`

// toolSession calls the agent tools on one design.
type toolSession struct {
	path string
	call func(name string, payload json.RawMessage) (json.RawMessage, error)
	// save writes the design when it has unsaved changes.
	save func() error
	// toolNames lists the tools the design's tool host offers.
	toolNames func() ([]string, error)
	// host is the in-process host of a design outside a project, nil when the
	// design is edited through the tool host's owner.
	host *toolhost.Host
}

// openSession opens the design at in. A design directly inside a project's
// .blueline folder is edited through the owner of the tool host, so it shares
// its in-memory copy with the app and with agents; any other design is opened
// in an in-process host with no one to approve requests.
func openSession(in string) (*toolSession, error) {
	path, err := filepath.Abs(in)
	if err != nil {
		return nil, fmt.Errorf("resolve %s: %w", in, err)
	}
	path = docpath.Canonical(path)
	project, root := projectOfDesign(path)
	if project == nil {
		return openInProcess(path)
	}
	if _, err := designfile.Load(path); err != nil {
		return nil, err
	}
	codeRoot, err := codeRootOf(root)
	if err != nil {
		return nil, err
	}
	client := &daemon.Client{ID: "cli-" + rand.Text(), MayStart: true}
	call := func(name string, payload json.RawMessage) (json.RawMessage, error) {
		return client.Call(context.Background(), root, codeRoot, name, payload)
	}
	return &toolSession{
		path: path,
		call: call,
		save: func() error {
			payload, _ := json.Marshal(map[string]string{"filePath": path})
			_, err := call("save", payload)
			return err
		},
		toolNames: func() ([]string, error) {
			owner, err := daemon.EnsureStarted(context.Background())
			if err != nil {
				return nil, err
			}
			definitions, err := toolhost.ToolDefinitions(implementation.Enabled(root), owner.Owner == toolbus.OwnerDaemon)
			if err != nil {
				return nil, err
			}
			names := make([]string, len(definitions))
			for i, d := range definitions {
				names[i] = d.Name
			}
			slices.Sort(names)
			return names, nil
		},
	}, nil
}

func openInProcess(path string) (*toolSession, error) {
	h := toolhost.NewHeadlessHost(nil, toolhost.DenyPermission(func(p agent.Permission) {
		fmt.Fprintf(os.Stderr, "denied: %s; there is no one to ask\n", describeRequest(p))
	}))
	if _, err := h.OpenHeadless(path); err != nil {
		return nil, err
	}
	return &toolSession{
		path: path,
		call: func(name string, payload json.RawMessage) (json.RawMessage, error) {
			result, err := h.Call(name, payload)
			if err != nil {
				return nil, err
			}
			var b bytes.Buffer
			enc := json.NewEncoder(&b)
			enc.SetEscapeHTML(false)
			if err := enc.Encode(result); err != nil {
				return nil, fmt.Errorf("encode result: %w", err)
			}
			return b.Bytes(), nil
		},
		save:      h.SaveChanged,
		toolNames: func() ([]string, error) { return h.ToolNames(), nil },
		host:      h,
	}, nil
}

func newInteractiveCmd() *cobra.Command {
	var in string
	cmd := &cobra.Command{
		Use:   "interactive -i <file.ble>",
		Short: "Call design tools by name from a line-based shell",
		Long: `Reads one tool call per line from stdin and prints each result. It uses the
tools an agent has, on one design opened from a file. read_skill lists the
reference files, and read_skill {"path":"execute.md"} has the doc API of execute.

A design in a project is edited through the Blueline app when it is running, or
else through its background process, so changes show in the app and unsaved
changes outlive this shell. Any other design is edited in memory here, and
unsaved changes are discarded when the shell exits.`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			session, err := openSession(in)
			if err != nil {
				return cliexit.Fail("interactive", err)
			}
			fmt.Fprintf(os.Stderr, "opened %s; type help for commands\n", session.path)
			err = interactiveLoop(session, os.Stdin, os.Stdout, os.Stderr)
			if session.host != nil && session.host.Dirty() {
				fmt.Fprintln(os.Stderr, "unsaved changes were discarded; call save to keep changes")
			}
			if err != nil {
				return cliexit.Fail("interactive", err)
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
and saves the design when the snippet changes it. A design in a project is edited
through the Blueline app when it is running, so the edit shows in the editor and
can be undone there. Use - to read the script from stdin.`,
		Args: cobra.ExactArgs(2),
		RunE: func(_ *cobra.Command, args []string) error {
			if err := runExec(args[0], args[1]); err != nil {
				return cliexit.Fail("exec", err)
			}
			return nil
		},
	}
}

// runExec runs one execute snippet against the design, saved when it changes
// the design.
func runExec(design, script string) error {
	var snippet []byte
	var err error
	if script == "-" {
		snippet, err = io.ReadAll(os.Stdin)
	} else {
		snippet, err = os.ReadFile(script) //nolint:gosec // G304: reads the script path the user passed
	}
	if err != nil {
		return err //nolint:wrapcheck // the error names the script it could not read
	}
	session, err := openSession(design)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(map[string]string{"filePath": session.path, "input": string(snippet)})
	if err != nil {
		return fmt.Errorf("encode the call: %w", err)
	}
	result, err := session.call("execute", payload)
	if err != nil {
		// The editId retry the error offers lives only as long as this process.
		return fmt.Errorf("%s\nnothing was saved", toolhost.WithoutRetryHint(err.Error()))
	}
	if err := session.save(); err != nil {
		return err
	}
	text, err := formatToolResult(result)
	if err != nil {
		return err
	}
	fmt.Println(text)
	return nil
}

// interactiveLoop runs the tool calls read from in until it ends or says exit.
// It fails only when in cannot be read.
func interactiveLoop(session *toolSession, in io.Reader, out, errOut io.Writer) error {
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
			return nil
		case "help":
			fmt.Fprintln(out, interactiveHelp)
			continue
		case "tools":
			names, err := session.toolNames()
			if err != nil {
				fmt.Fprintf(errOut, "tools: %v\n", err)
			}
			for _, tool := range names {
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
		if spec, _ := toolspec.Lookup(name); spec.TakesFilePath && fields["filePath"] == nil {
			fields["filePath"], _ = json.Marshal(session.path)
		}
		raw, err := json.Marshal(fields)
		if err != nil {
			fmt.Fprintf(errOut, "%s: %v\n", name, err)
			continue
		}
		result, err := session.call(name, raw)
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
	if err := sc.Err(); err != nil {
		return fmt.Errorf("read tool calls: %w", err)
	}
	return nil
}

// formatToolResult renders a JSON result as one line: text as it is, anything
// else as JSON. An image is written to a temporary file, which the line names as
// "image" beside the image's details.
func formatToolResult(result json.RawMessage) (string, error) {
	switch decoded := toolhost.DecodeResult(result).(type) {
	case string:
		return decoded, nil
	case *toolhost.ImageResult:
		image := decoded
		exts, _ := mime.ExtensionsByType(image.MimeType)
		pattern := "blueline-*"
		if len(exts) > 0 {
			pattern += exts[0]
		}
		f, err := os.CreateTemp("", pattern)
		if err != nil {
			return "", fmt.Errorf("save image: %w", err)
		}
		_, err = f.Write(image.Data)
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return "", fmt.Errorf("save image: %w", err)
		}
		info := maps.Clone(image.Info)
		if info == nil {
			info = map[string]any{}
		}
		info["image"] = f.Name()
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(info); err != nil {
			return "", fmt.Errorf("encode result: %w", err)
		}
		return strings.TrimSuffix(b.String(), "\n"), nil
	}
	var b bytes.Buffer
	if err := json.Compact(&b, result); err != nil {
		return "", fmt.Errorf("encode result: %w", err)
	}
	return b.String(), nil
}
