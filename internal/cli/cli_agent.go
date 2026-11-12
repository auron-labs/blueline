package cli

// cli_agent.go: `maquette-cli agent` runs a locally installed agent on a design
// without the app, and `maquette-cli interactive` calls the same tools by hand.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"maquette/internal/agent"
	"maquette/internal/appdata"
	"maquette/internal/errreport"
	"maquette/internal/mqt"
	"maquette/internal/projects"
	"maquette/internal/session"
	"maquette/internal/tools"
	"mime"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
)

const (
	exitFailed      = 1
	exitUsage       = 2
	exitInterrupted = 130
)

const agentUsage = `usage: maquette-cli agent -o out.mqt -p "prompt" [flags]
       maquette-cli agent -i in.mqt --export image.png [--export-type png|jpeg|webp|pdf|svg|html] [--export-scale n]
       maquette-cli agent --list-agents
       maquette-cli agent --list-models [--agent name]

  -o, --out path         design the agent writes; made when missing, edited in place when it exists
  -i, --in path          start from this design: it is copied to --out and never changed
  -p, --prompt text      what to design (or give it after --)
  -f, --prompt-file path attach a PNG or JPEG image or a text file; repeatable
      --force            replace an existing --out that differs from --in
      --agent name       local agent to use (default: the first found)
      --model id         model, as listed by --list-models
      --effort level     reasoning effort
      --export path      also export the finished design to this file
      --export-type t    png, jpeg, webp, pdf, svg or html (default: from the file name, else png)
      --export-scale n   raster export scale (default 2)

The agent's text and tool calls stream to stderr and the design path is printed on
stdout. Requests for anything beyond Maquette's own tools, such as deleting a design,
are denied: there is no one to ask.`

type stringList []string

func (l *stringList) String() string     { return strings.Join(*l, ",") }
func (l *stringList) Set(v string) error { *l = append(*l, v); return nil }

type agentFlags struct {
	in, out, prompt                 string
	promptFiles                     stringList
	export, exportType, exportScale string
	agent, model, effort            string
	listAgents, listModels, force   bool
}

// parseAgentFlags reads the command line. ok is false when the process should
// exit with code instead of running.
func parseAgentFlags(args []string) (f agentFlags, code int, ok bool) {
	fs := flag.NewFlagSet("agent", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	for _, v := range []struct {
		dst   *string
		names []string
	}{
		{&f.in, []string{"in", "i"}},
		{&f.out, []string{"out", "o"}},
		{&f.prompt, []string{"prompt", "p"}},
		{&f.export, []string{"export"}},
		{&f.exportType, []string{"export-type"}},
		{&f.exportScale, []string{"export-scale"}},
		{&f.agent, []string{"agent"}},
		{&f.model, []string{"model"}},
		{&f.effort, []string{"effort"}},
	} {
		for _, name := range v.names {
			fs.StringVar(v.dst, name, "", "")
		}
	}
	fs.Var(&f.promptFiles, "prompt-file", "")
	fs.Var(&f.promptFiles, "f", "")
	fs.BoolVar(&f.listAgents, "list-agents", false, "")
	fs.BoolVar(&f.listModels, "list-models", false, "")
	fs.BoolVar(&f.force, "force", false, "")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Println(agentUsage)
			return f, 0, false
		}
		fmt.Fprintln(os.Stderr, "agent:", err)
		fmt.Fprintln(os.Stderr, "run `maquette-cli agent -h` for usage")
		return f, exitUsage, false
	}
	if rest := strings.Join(fs.Args(), " "); rest != "" {
		if f.prompt != "" {
			fmt.Fprintln(os.Stderr, "agent: give the prompt with --prompt or after --, not both")
			return f, exitUsage, false
		}
		f.prompt = rest
	}
	f.prompt = strings.TrimSpace(f.prompt)
	return f, 0, true
}

func cliAgent(args []string) int {
	f, code, ok := parseAgentFlags(args)
	if !ok {
		return code
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// A second interrupt ends the process even if the agent is slow to stop.
	go func() { <-ctx.Done(); stop() }()
	switch {
	case f.listAgents:
		return listAgents()
	case f.listModels:
		return listModels(ctx, f)
	case f.prompt == "" && len(f.promptFiles) == 0 && f.export != "" && f.in != "":
		return exportDesign(f.in, f)
	}
	return runAgentCommand(ctx, f)
}

func fail(code int, format string, a ...any) int {
	fmt.Fprintf(os.Stderr, "agent: "+format+"\n", a...)
	return code
}

func selectProvider(name string) (agent.Provider, error) {
	providers, err := agent.DetectProviders()
	if err != nil {
		return agent.Provider{}, err
	}
	if len(providers) == 0 {
		return agent.Provider{}, errors.New("no supported local agents found; install an ACP harness or adapter and sign in with its CLI")
	}
	if name == "" {
		return providers[0], nil
	}
	// "codex" names "Codex · CLI".
	short := func(p agent.Provider) string { return strings.TrimSpace(strings.SplitN(p.Name, "·", 2)[0]) }
	var match []agent.Provider
	for _, p := range providers {
		if strings.EqualFold(p.Name, name) || strings.EqualFold(short(p), name) {
			match = append(match, p)
		}
	}
	switch len(match) {
	case 0:
		return agent.Provider{}, fmt.Errorf("no local agent named %q; --list-agents shows what is installed", name)
	case 1:
		return match[0], nil
	}
	return agent.Provider{}, fmt.Errorf("%q matches more than one local agent; use the full name from --list-agents", name)
}

func listAgents() int {
	providers, err := agent.DetectProviders()
	if err != nil {
		return fail(exitFailed, "%v", err)
	}
	if len(providers) == 0 {
		return fail(exitFailed, "no supported local agents found; install an ACP harness or adapter and sign in with its CLI")
	}
	for _, p := range providers {
		fmt.Println(p.Name)
	}
	return 0
}

// listModels prints the models and efforts the agent offers, one tab-separated
// line each, with "default" marking the ones used when none is chosen.
func listModels(ctx context.Context, f agentFlags) int {
	provider, err := selectProvider(f.agent)
	if err != nil {
		return fail(exitFailed, "%v", err)
	}
	dir, _ := os.Getwd()
	options, err := provider.Options(ctx, dir)
	if err != nil {
		return fail(exitFailed, "%v", err)
	}
	printChoices := func(kind, defaultID string, choices []agent.Choice) {
		for _, c := range choices {
			mark := ""
			if c.ID == defaultID {
				mark = "\tdefault"
			}
			fmt.Printf("%s\t%s\t%s%s\n", kind, c.ID, c.Name, mark)
		}
	}
	printChoices("model", options.DefaultModel, options.Models)
	efforts := options.EffortsFor(f.model)
	printChoices("effort", efforts.Default, efforts.Choices)
	return 0
}

func exportDesign(path string, f agentFlags) int {
	d, err := tools.LoadDesign(path)
	if err != nil {
		return fail(exitFailed, "%v", err)
	}
	s := session.New(d)
	return exportAs(s, path, f)
}

func exportAs(s *session.Session, path string, f agentFlags) int {
	s.LoadMissingFonts()
	args := []string{"-o", f.export}
	if f.exportType != "" {
		args = append(args, "-f", f.exportType)
	}
	if f.exportScale != "" {
		args = append(args, "--scale", f.exportScale)
	}
	out, err := cliExport(s, path, args)
	if err != nil {
		errreport.Capture(err)
		return fail(exitFailed, "export: %v", err)
	}
	fmt.Println(out)
	return 0
}

// agentRequestText is the request with the contents of the attached text
// files, and the attached images' paths.
func agentRequestText(f agentFlags) (text string, images []string, err error) {
	files, refused := tools.AcceptAttachments(nil, f.promptFiles)
	if len(refused) > 0 {
		return "", nil, errors.New(strings.Join(refused, "\n"))
	}
	images, section, err := tools.ReadAttachments(files)
	if err != nil {
		return "", nil, err
	}
	return f.prompt + section, images, nil
}

// prepareAgentOutput makes out the design the agent edits: new, the existing
// file edited in place, or a copy of in.
func prepareAgentOutput(in, out string, force bool) error {
	_, statErr := os.Stat(out)
	if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return fmt.Errorf("check output: %w", statErr)
	}
	exists := statErr == nil
	if in == "" || mqt.CanonicalDocumentPath(in) == mqt.CanonicalDocumentPath(out) {
		if exists {
			_, err := tools.LoadDesign(out)
			return err
		}
		return writeNewDesign(out)
	}
	source, err := os.ReadFile(in) //nolint:gosec // G304: the person running the command names this file
	if err != nil {
		return fmt.Errorf("read input: %w", err)
	}
	if _, err := tools.LoadDesign(in); err != nil {
		return fmt.Errorf("%s: %w", in, err)
	}
	if exists && !force {
		return fmt.Errorf("%s already exists; use --force to replace it", out)
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil { //nolint:gosec // G301: the folder the person asked to write a design into gets ordinary permissions
		return fmt.Errorf("create output folder: %w", err)
	}
	// Copy the file as it is rather than re-serialising, so nothing in it changes.
	return appdata.WriteFileAtomic(out, source, 0o644)
}

func writeNewDesign(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // G301: the folder the person asked to write a design into gets ordinary permissions
		return fmt.Errorf("create output folder: %w", err)
	}
	return tools.WriteDesign(path, mqt.NewDocument())
}

// agentStream prints an agent's activity as it happens. Tool calls are labelled
// by what the agent said it was doing; a terminal gets symbols and a pipe gets
// plain tags.
type agentStream struct {
	mu      sync.Mutex
	w       io.Writer
	tty     bool
	midLine bool
	spoke   bool
	calls   map[string]*agent.Call
}

func newAgentStream(w *os.File) *agentStream {
	info, err := w.Stat()
	return &agentStream{w: w, tty: err == nil && info.Mode()&os.ModeCharDevice != 0, calls: map[string]*agent.Call{}}
}

func (s *agentStream) endLine() {
	if s.midLine {
		fmt.Fprintln(s.w)
		s.midLine = false
	}
}

func (s *agentStream) event(e agent.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.Call == nil {
		if e.NewMessage {
			s.endLine()
		}
		fmt.Fprint(s.w, e.Text)
		s.spoke = s.spoke || e.Text != ""
		s.midLine = !strings.HasSuffix(e.Text, "\n")
		return
	}
	known, seen := s.calls[e.Call.ID]
	call := e.Call
	if seen {
		call = known.Merge(*e.Call)
	}
	s.calls[call.ID] = call
	if !seen {
		s.endLine()
		fmt.Fprintln(s.w, s.mark("•", "tool:"), call.Label())
	}
	if call.Status == agent.ToolFailed && (!seen || known.Status != agent.ToolFailed) {
		s.endLine()
		reason := call.Error
		if reason == "" {
			reason = "failed"
		}
		fmt.Fprintln(s.w, s.mark("✗", "tool:"), call.Label()+":", reason)
	}
}

func (s *agentStream) mark(symbol, tag string) string {
	if s.tty {
		return symbol
	}
	return tag
}

func (s *agentStream) notef(format string, a ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.endLine()
	fmt.Fprintf(s.w, format+"\n", a...)
}

func (s *agentStream) summary(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.spoke && text != "" {
		fmt.Fprintln(s.w, text)
	}
	s.endLine()
}

func describeRequest(p agent.Permission) string {
	if p.Detail == "" {
		return p.Title
	}
	return p.Title + " (" + strings.Split(p.Detail, "\n")[0] + ")"
}

func runAgentCommand(ctx context.Context, f agentFlags) int {
	switch {
	case f.prompt == "":
		return fail(exitUsage, "a prompt is required: --prompt text, or text after --")
	case f.out == "":
		return fail(exitUsage, "--out is required")
	}
	request, images, err := agentRequestText(f)
	if err != nil {
		return fail(exitUsage, "%v", err)
	}
	provider, err := selectProvider(f.agent)
	if err != nil {
		return fail(exitFailed, "%v", err)
	}
	out, err := filepath.Abs(f.out)
	if err != nil {
		return fail(exitFailed, "%v", err)
	}
	if err := prepareAgentOutput(f.in, out, f.force); err != nil {
		return fail(exitFailed, "%v", err)
	}
	out = mqt.CanonicalDocumentPath(out)
	project, workDir := projectOfDesign(out)

	stream := newAgentStream(os.Stderr)
	deny := tools.DenyPermission(func(p agent.Permission) { stream.notef("denied: %s; there is no one to ask", describeRequest(p)) })
	h := tools.NewHeadlessHost(project, deny)
	if _, err := h.OpenHeadless(out); err != nil {
		return fail(exitFailed, "%v", err)
	}
	sockDir, err := os.MkdirTemp("", "maquette-")
	if err != nil {
		return fail(exitFailed, "%v", err)
	}
	defer func() { _ = os.RemoveAll(sockDir) }()
	sock := filepath.Join(sockDir, "tools.sock")
	ln, err := tools.ServeSocket(h, sock)
	if err != nil {
		return fail(exitFailed, "%v", err)
	}
	defer func() { _ = ln.Close() }()

	token, req, err := h.StartTurn(ctx, tools.TurnStart{
		Project: project, Design: out, System: h.Session(out).Doc.DesignSystemContext(), Libraries: h.Session(out).Doc.LibraryContexts(), WorkDir: workDir,
		Request: request, Images: images, Model: f.model, Effort: f.effort, Socket: sock,
		Permit:  func(_ context.Context, p agent.Permission) (agent.Decision, error) { return deny(p) },
		OnEvent: stream.event,
	})
	if err != nil {
		return fail(exitFailed, "%v", err)
	}
	summary, runErr := provider.Run(ctx, req)
	h.EndTurn(token)
	// Edits are validated one by one, so what the agent did before stopping is
	// a valid design; keep it.
	saveErr := h.SaveChanged()
	if saveErr != nil {
		errreport.Capture(saveErr)
		fmt.Fprintln(os.Stderr, "agent:", saveErr)
	}
	switch {
	case ctx.Err() != nil:
		stream.notef("interrupted; the changes made so far are saved in %s", out)
		return exitInterrupted
	case runErr != nil:
		errreport.Capture(runErr)
		stream.notef("agent: %v\nThe changes made so far are saved in %s", runErr, out)
		return exitFailed
	case saveErr != nil:
		return exitFailed
	}
	stream.summary(summary)
	if f.export != "" {
		if code := exportAs(h.Session(out), out, f); code != 0 {
			return code
		}
	}
	fmt.Println(out)
	return 0
}

const interactiveHelp = `Call a tool as: <tool> [json payload], for example:
  read_skill
  execute {"input":"return doc.tree()"}
read_skill explains the tools and the doc API of execute. A tool that takes a
filePath uses this shell's design when the payload has none.
Other commands: tools (list tool names), help, exit.
Changes stay in memory until you call save.`

// openHeadless opens the design at in with the tools an agent has and no one
// to approve requests. It returns the host and the design's canonical path.
func openHeadless(in string) (*tools.Host, string, error) {
	path, err := filepath.Abs(in)
	if err != nil {
		return nil, "", fmt.Errorf("resolve %s: %w", in, err)
	}
	path = mqt.CanonicalDocumentPath(path)
	project, _ := projectOfDesign(path)
	h := tools.NewHeadlessHost(project, tools.DenyPermission(func(p agent.Permission) {
		fmt.Fprintf(os.Stderr, "denied: %s; there is no one to ask\n", describeRequest(p))
	}))
	if _, err := h.OpenHeadless(path); err != nil {
		return nil, "", err
	}
	return h, path, nil
}

// cliInteractive reads tool calls from stdin, one per line, and prints each
// result. It uses the tools an agent has, on one design opened from a file.
func cliInteractive(args []string) int {
	fs := flag.NewFlagSet("interactive", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var in string
	fs.StringVar(&in, "in", "", "")
	fs.StringVar(&in, "i", "", "")
	if err := fs.Parse(args); err != nil || in == "" {
		fmt.Fprintln(os.Stderr, "usage: maquette-cli interactive -i <file.mqt>")
		return exitUsage
	}
	h, path, err := openHeadless(in)
	if err != nil {
		return fail(exitFailed, "%v", err)
	}
	fmt.Fprintf(os.Stderr, "opened %s; type help for commands\n", path)
	interactiveLoop(h, path, os.Stdin, os.Stdout, os.Stderr)
	if h.Dirty() {
		fmt.Fprintln(os.Stderr, "unsaved changes were discarded; call save to keep changes")
	}
	return 0
}

// cliExec runs `maquette-cli exec <file.mqt> <script.js|->`: one execute
// snippet against the design, saved when it changes the design.
func cliExec(args []string) int {
	if len(args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: maquette-cli exec <file.mqt> <script.js|->")
		return exitUsage
	}
	failed := func(err error) int {
		fmt.Fprintln(os.Stderr, "exec:", err)
		return exitFailed
	}
	var snippet []byte
	var err error
	if args[1] == "-" {
		snippet, err = io.ReadAll(os.Stdin)
	} else {
		snippet, err = os.ReadFile(args[1])
	}
	if err != nil {
		return failed(err)
	}
	h, path, err := openHeadless(args[0])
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
		if snippetErr, ok := errors.AsType[*tools.SnippetError](err); ok {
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

func interactiveLoop(h *tools.Host, design string, in io.Reader, out, errOut io.Writer) {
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
			for _, tool := range tools.ToolNames() {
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
		if _, ok := fields["filePath"]; !ok && tools.TakesFilePath(name) {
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
	case *tools.ImageResult:
		exts, _ := mime.ExtensionsByType(r.MimeType)
		pattern := "maquette-*"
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

// projectOfDesign finds the project a design belongs to and the folder an
// agent works in: a design directly in a folder's .maquette directory belongs to
// that folder's project. Any other design stands alone, and its own folder is
// the working directory. path must be canonical.
func projectOfDesign(path string) (project *projects.Project, workDir string) {
	dir := filepath.Dir(path)
	if filepath.Base(dir) != projects.DesignDirName {
		return nil, dir
	}
	root := filepath.Dir(dir)
	return &projects.Project{Name: filepath.Base(root), Path: root}, root
}
