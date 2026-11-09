package editor

// cli_agent.go: `penpoc agent` runs a locally installed agent on a design
// without the app, and `penpoc interactive` calls the same tools by hand.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"

	"penpoc/internal/agent"
	"penpoc/internal/errreport"
	"penpoc/internal/pen"
)

const (
	exitFailed      = 1
	exitUsage       = 2
	exitInterrupted = 130
)

const agentUsage = `usage: penpoc agent -o out.pen -p "prompt" [flags]
       penpoc agent -i in.pen --export image.png [--export-type png|jpeg|webp|pdf|svg] [--export-scale n]
       penpoc agent --list-agents
       penpoc agent --list-models [--agent name]

  -o, --out path         design the agent writes; made when missing, edited in place when it exists
  -i, --in path          start from this design: it is copied to --out and never changed
  -p, --prompt text      what to design (or give it after --)
  -f, --prompt-file path attach a PNG or JPEG image or a text file; repeatable
      --force            replace an existing --out that differs from --in
      --agent name       local agent to use (default: the first found)
      --model id         model, as listed by --list-models
      --effort level     reasoning effort
      --export path      also export the finished design to this file
      --export-type t    png, jpeg, webp, pdf or svg (default: from the file name, else png)
      --export-scale n   raster export scale (default 2)

The agent's text and tool calls stream to stderr and the design path is printed on
stdout. Requests for anything beyond Penpoc's own tools, such as deleting a design,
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
		{&f.in, []string{"in", "i"}}, {&f.out, []string{"out", "o"}}, {&f.prompt, []string{"prompt", "p"}},
		{&f.export, []string{"export"}}, {&f.exportType, []string{"export-type"}}, {&f.exportScale, []string{"export-scale"}},
		{&f.agent, []string{"agent"}}, {&f.model, []string{"model"}}, {&f.effort, []string{"effort"}},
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
		fmt.Fprintln(os.Stderr, "run `penpoc agent -h` for usage")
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

// selectProvider picks the local agent --agent names, or the first found.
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
	print := func(kind, defaultID string, choices []agent.Choice) {
		for _, c := range choices {
			mark := ""
			if c.ID == defaultID {
				mark = "\tdefault"
			}
			fmt.Printf("%s\t%s\t%s%s\n", kind, c.ID, c.Name, mark)
		}
	}
	print("model", options.DefaultModel, options.Models)
	efforts := options.EffortsFor(f.model)
	print("effort", efforts.Default, efforts.Choices)
	return 0
}

// exportDesign exports a design that already exists, without running an agent.
func exportDesign(path string, f agentFlags) int {
	d, err := loadDocFile(path)
	if err != nil {
		return fail(exitFailed, "%v", err)
	}
	pen.TextMeasure = pen.EstimateMeasurer{}
	s := newSession(d)
	s.refresh()
	return exportAs(s, path, f)
}

func exportAs(s *session, path string, f agentFlags) int {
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
	files, refused := acceptAttachments(nil, f.promptFiles)
	if len(refused) > 0 {
		return "", nil, errors.New(strings.Join(refused, "\n"))
	}
	images, section, err := readAttachments(files)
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
		return statErr
	}
	exists := statErr == nil
	if in == "" || canonicalDocumentPath(in) == canonicalDocumentPath(out) {
		if exists {
			_, err := loadDocFile(out)
			return err
		}
		return writeNewDesign(out)
	}
	source, err := os.ReadFile(in)
	if err != nil {
		return err
	}
	if _, err := loadDocFile(in); err != nil {
		return fmt.Errorf("%s: %w", in, err)
	}
	if exists && !force {
		return fmt.Errorf("%s already exists; use --force to replace it", out)
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	// Copy the file as it is rather than re-serialising, so nothing in it changes.
	return writeFileAtomic(out, source)
}

func writeNewDesign(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return writeDesignFile(path, pen.NewDocument())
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
		call = mergeCall(*known, *e.Call)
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

// note prints a line of the command's own, such as a denied request.
func (s *agentStream) note(format string, a ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.endLine()
	fmt.Fprintf(s.w, format+"\n", a...)
}

// summary prints the agent's closing message unless it already streamed text.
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
	executable, err := os.Executable()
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
	out = canonicalDocumentPath(out)
	project, workDir := projectOfDesign(out)

	stream := newAgentStream(os.Stderr)
	deny := denyPermission(func(p agent.Permission) { stream.note("denied: %s; there is no one to ask", describeRequest(p)) })
	h := newHeadlessHost(project)
	h.askExternal = deny
	if _, err := h.openHeadless(out); err != nil {
		return fail(exitFailed, "%v", err)
	}
	sockDir, err := os.MkdirTemp("", "penpoc-")
	if err != nil {
		return fail(exitFailed, "%v", err)
	}
	defer os.RemoveAll(sockDir)
	sock := filepath.Join(sockDir, "tools.sock")
	ln, err := serveToolSocket(h, sock)
	if err != nil {
		return fail(exitFailed, "%v", err)
	}
	defer ln.Close()

	token, err := h.beginTurn(project, out)
	if err != nil {
		return fail(exitFailed, "%v", err)
	}
	h.askInTurn(token, deny)
	prompt, err := buildAgentPrompt(out, project, h.sessions[out].doc.DesignSystemContext(), []agentMessage{}, request, nil, "")
	if err != nil {
		return fail(exitFailed, "%v", err)
	}
	summary, runErr := provider.Run(ctx, agent.Request{
		Prompt: prompt, Images: images, Dir: workDir, Model: f.model, Effort: f.effort,
		Tools:   agent.ToolServer{Command: executable, Args: []string{"mcp"}, Env: map[string]string{agentTurnEnv: token, toolSocketEnv: sock}},
		Permit:  func(_ context.Context, p agent.Permission) (agent.Decision, error) { return deny(p) },
		OnEvent: stream.event,
	})
	h.endTurn(token)
	// Edits are validated one by one, so what the agent did before stopping is
	// a valid design; keep it.
	saveErr := h.saveChanged()
	if saveErr != nil {
		errreport.Capture(saveErr)
		fmt.Fprintln(os.Stderr, "agent:", saveErr)
	}
	switch {
	case ctx.Err() != nil:
		stream.note("interrupted; the changes made so far are saved in %s", out)
		return exitInterrupted
	case runErr != nil:
		errreport.Capture(runErr)
		stream.note("agent: %v\nThe changes made so far are saved in %s", runErr, out)
		return exitFailed
	case saveErr != nil:
		return exitFailed
	}
	stream.summary(summary)
	if f.export != "" {
		if code := exportAs(h.sessions[out], out, f); code != 0 {
			return code
		}
	}
	fmt.Println(out)
	return 0
}

// ---------- interactive ----------

const interactiveHelp = `Call a tool as: <tool> [json payload], for example:
  get_app_state
  execute {"filePath":"/path/design.pen","input":"return doc.children()"}
Other commands: tools (list tool names), help, exit.
Changes stay in memory until you call save {"filePath":...}.`

// cliInteractive reads tool calls from stdin, one per line, and prints each
// result. It uses the tools an agent has, on one design opened from a file.
func cliInteractive(args []string) int {
	fs := flag.NewFlagSet("interactive", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var in string
	fs.StringVar(&in, "in", "", "")
	fs.StringVar(&in, "i", "", "")
	if err := fs.Parse(args); err != nil || in == "" {
		fmt.Fprintln(os.Stderr, "usage: penpoc interactive -i <file.pen>")
		return exitUsage
	}
	path, err := filepath.Abs(in)
	if err != nil {
		return fail(exitFailed, "%v", err)
	}
	path = canonicalDocumentPath(path)
	project, _ := projectOfDesign(path)
	h := newHeadlessHost(project)
	h.askExternal = denyPermission(func(p agent.Permission) {
		fmt.Fprintf(os.Stderr, "denied: %s; there is no one to ask\n", describeRequest(p))
	})
	if _, err := h.openHeadless(path); err != nil {
		return fail(exitFailed, "%v", err)
	}
	fmt.Fprintf(os.Stderr, "opened %s; type help for commands\n", path)
	interactiveLoop(h, os.Stdin, os.Stdout, os.Stderr)
	for _, s := range h.sessions {
		if s.ws.Dirty {
			fmt.Fprintln(os.Stderr, "unsaved changes were discarded; call save to keep changes")
			break
		}
	}
	return 0
}

func interactiveLoop(h *toolHost, in io.Reader, out, errOut io.Writer) {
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
			for _, tool := range toolNames() {
				fmt.Fprintln(out, tool)
			}
			continue
		}
		if payload == "" {
			payload = "{}"
		}
		if !json.Valid([]byte(payload)) {
			fmt.Fprintf(errOut, "%s: the payload is not valid JSON\n", name)
			continue
		}
		result, err := h.call(name, json.RawMessage(payload))
		if err != nil {
			fmt.Fprintf(errOut, "%s: %v\n", name, err)
			continue
		}
		fmt.Fprintln(out, formatToolResult(result))
	}
}

func toolNames() []string {
	var tools []struct {
		Name string `json:"name"`
	}
	_ = json.Unmarshal(mcpToolsJSON, &tools)
	names := make([]string, len(tools))
	for i, t := range tools {
		names[i] = t.Name
	}
	slices.Sort(names)
	return names
}

// formatToolResult renders a result for reading: text as it is, an image by
// its size, anything else as indented JSON.
func formatToolResult(result any) string {
	switch r := result.(type) {
	case string:
		return r
	case *imageResult:
		info, _ := json.Marshal(r.Info)
		return fmt.Sprintf("image %s, %d bytes %s", r.MimeType, len(r.Data), info)
	}
	raw, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return err.Error()
	}
	return string(raw)
}
