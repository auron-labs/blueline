package cli

// cli_agent.go: `blueline-cli agent` runs a locally installed agent on a design
// without the app.

import (
	"blueline/internal/agent"
	"blueline/internal/agentchat"
	"blueline/internal/atomicfile"
	"blueline/internal/ble"
	"blueline/internal/cliexit"
	"blueline/internal/designfile"
	"blueline/internal/docpath"
	"blueline/internal/projectlock"
	"blueline/internal/projects"
	"blueline/internal/session"
	"blueline/internal/toolbus"
	"blueline/internal/toolhost"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

type agentFlags struct {
	in, out, prompt               string
	promptFiles                   []string
	export, exportType            string
	exportScale                   float64
	agent, model, effort          string
	listAgents, listModels, force bool
}

func newAgentCmd() *cobra.Command {
	var f agentFlags
	cmd := &cobra.Command{
		Use:   "agent [-o out.ble] [-p prompt | -- prompt...]",
		Short: "Run a local agent on a design",
		Long: `Runs a locally installed agent on a design, with the same discovery,
instructions and tools as the Agent panel. The agent's text and tool calls
stream to stderr and the design path is printed on stdout. Requests for anything
beyond Blueline's own tools, such as deleting a design, are denied: there is no
one to ask.

With --in and --export but no prompt, the design is exported without running an
agent.`,
		Example: `  blueline-cli agent -o .blueline/login.ble -p "Design a sign-in screen"
  blueline-cli agent -i login.ble -o login-v2.ble -f reference.png --export login-v2.png -- Add a social sign-in row
  blueline-cli agent --list-agents
  blueline-cli agent --list-models --agent codex`,
		Args: cobra.ArbitraryArgs,
		RunE: func(_ *cobra.Command, args []string) error {
			if rest := strings.Join(args, " "); rest != "" {
				if f.prompt != "" {
					return cliexit.Misuse("agent", "give the prompt with --prompt or after --, not both")
				}
				f.prompt = rest
			}
			f.prompt = strings.TrimSpace(f.prompt)
			f.exportType = strings.ToLower(f.exportType)

			ctx, stop := cliexit.InterruptContext(context.Background())
			defer stop()
			switch {
			case f.listAgents:
				return listAgents()
			case f.listModels:
				return listModels(ctx, f)
			case f.prompt == "" && len(f.promptFiles) == 0 && f.export != "" && f.in != "":
				return exportDesign(f.in, f)
			}
			return runAgentCommand(ctx, f)
		},
	}
	// Stop at the first argument so everything after it is the prompt.
	cmd.Flags().SetInterspersed(false)
	cmd.Flags().StringVarP(&f.out, "out", "o", "", "design the agent writes; made when missing, edited in place when it exists")
	cmd.Flags().StringVarP(&f.in, "in", "i", "", "start from this design: it is copied to --out and never changed")
	cmd.Flags().StringVarP(&f.prompt, "prompt", "p", "", "what to design (or give it after --)")
	cmd.Flags().StringArrayVarP(&f.promptFiles, "prompt-file", "f", nil, "attach a PNG or JPEG image or a text file; repeatable")
	cmd.Flags().BoolVar(&f.force, "force", false, "replace an existing --out that differs from --in")
	cmd.Flags().StringVar(&f.agent, "agent", "", "local agent to use, as listed by --list-agents (default: the first found)")
	cmd.Flags().StringVar(&f.model, "model", "", "model, as listed by --list-models")
	cmd.Flags().StringVar(&f.effort, "effort", "", "reasoning effort")
	cmd.Flags().StringVar(&f.export, "export", "", "also export the finished design to this file")
	cmd.Flags().StringVar(&f.exportType, "export-type", "", "export format: png, jpeg, webp, pdf, svg or html (default: from the file name, else png)")
	cmd.Flags().Float64Var(&f.exportScale, "export-scale", defaultExportScale, "raster export scale")
	cmd.Flags().BoolVar(&f.listAgents, "list-agents", false, "list the local agents found")
	cmd.Flags().BoolVar(&f.listModels, "list-models", false, "list models and efforts, for --agent if given")
	return cmd
}

var errNoAgents = errors.New("no supported local agents found; install an ACP harness or adapter and sign in with its CLI")

func selectProvider(name string) (agent.Provider, error) {
	providers, err := agent.DetectProviders()
	if err != nil {
		return agent.Provider{}, err
	}
	if len(providers) == 0 {
		return agent.Provider{}, errNoAgents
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

func listAgents() error {
	providers, err := agent.DetectProviders()
	if err == nil && len(providers) == 0 {
		err = errNoAgents
	}
	if err != nil {
		return cliexit.Fail("agent", err)
	}
	for _, p := range providers {
		fmt.Println(p.Name)
	}
	return nil
}

// listModels prints the models and efforts the agent offers, one tab-separated
// line each, with "default" marking the ones used when none is chosen.
func listModels(ctx context.Context, f agentFlags) error {
	provider, err := selectProvider(f.agent)
	if err != nil {
		return cliexit.Fail("agent", err)
	}
	dir, err := os.Getwd()
	if err != nil {
		return cliexit.Fail("agent", err)
	}
	options, err := provider.Options(ctx, dir)
	if err != nil {
		return cliexit.Fail("agent", err)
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
	return nil
}

// exportDesign exports the design at path as f's export flags say.
func exportDesign(path string, f agentFlags) error {
	s, err := session.Load(path)
	if err != nil {
		return cliexit.Fail("agent", err)
	}
	out, err := runExport(s, path, exportOptions{out: f.export, format: f.exportType, scale: f.exportScale})
	if err != nil {
		return cliexit.Fail("agent: export", err)
	}
	fmt.Println(out)
	return nil
}

// agentRequestText is the request with the contents of the attached text
// files, and the attached images' paths.
func agentRequestText(f agentFlags) (text string, images []string, err error) {
	files, refused := toolhost.AcceptAttachments(nil, f.promptFiles)
	if len(refused) > 0 {
		return "", nil, errors.New(strings.Join(refused, "\n"))
	}
	images, section, err := toolhost.ReadAttachments(files)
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
	if in == "" || docpath.Canonical(in) == docpath.Canonical(out) {
		if exists {
			_, err := designfile.Load(out)
			return err
		}
		return writeNewDesign(out)
	}
	source, err := os.ReadFile(in) //nolint:gosec // G304: the person running the command names this file
	if err != nil {
		return fmt.Errorf("read input: %w", err)
	}
	if _, err := designfile.Load(in); err != nil {
		return fmt.Errorf("%s: %w", in, err)
	}
	if exists && !force {
		return fmt.Errorf("%s already exists; use --force to replace it", out)
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil { //nolint:gosec // G301: the folder the person asked to write a design into gets ordinary permissions
		return fmt.Errorf("create output folder: %w", err)
	}
	// Copy the file as it is rather than re-serialising, so nothing in it changes.
	return atomicfile.WriteFile(out, source, 0o644)
}

func writeNewDesign(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // G301: the folder the person asked to write a design into gets ordinary permissions
		return fmt.Errorf("create output folder: %w", err)
	}
	_, err := designfile.Write(path, ble.NewDocument())
	return err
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
	turn    agentchat.Turn
}

func newAgentStream(w *os.File) *agentStream {
	return &agentStream{w: w, tty: term.IsTerminal(int(w.Fd())), turn: agentchat.NewTurn(time.Now())}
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
	var known *agent.Call
	if e.Call != nil {
		if c := s.call(e.Call.ID); c != nil {
			known = new(*c)
		}
	}
	s.turn.Apply(e, time.Now())
	if e.Call == nil {
		if e.NewMessage {
			s.endLine()
		}
		fmt.Fprint(s.w, e.Text)
		s.spoke = s.spoke || e.Text != ""
		s.midLine = !strings.HasSuffix(e.Text, "\n")
		return
	}
	call := s.call(e.Call.ID)
	if known == nil {
		s.endLine()
		fmt.Fprintln(s.w, s.mark("•", "tool:"), call.Label())
	}
	if call.Status == agent.ToolFailed && (known == nil || known.Status != agent.ToolFailed) {
		s.endLine()
		reason := call.Error
		if reason == "" {
			reason = "failed"
		}
		fmt.Fprintln(s.w, s.mark("✗", "tool:"), call.Label()+":", reason)
	}
}

// call is the turn's call with the ID, or nil.
// Unlike Turn.CallStep it matches an empty ID too, which a provider may send
// and the turn keeps as a step.
func (s *agentStream) call(id string) *agent.Call {
	for _, step := range s.turn.Steps {
		if step.Call != nil && step.Call.ID == id {
			return step.Call
		}
	}
	return nil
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

// activity returns the calls in start order and the latest reported usage.
func (s *agentStream) activity() ([]agent.Call, agent.Usage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.turn.Calls(), s.turn.Usage
}

func describeRequest(p agent.Permission) string {
	if p.Detail == "" {
		return p.Title
	}
	return p.Title + " (" + strings.Split(p.Detail, "\n")[0] + ")"
}

func runAgentCommand(ctx context.Context, f agentFlags) error {
	out, err := runHeadlessAgent(ctx, f, newAgentStream(os.Stderr))
	if err != nil {
		return err
	}
	if f.export != "" {
		// The design as the agent saved it.
		if err := exportDesign(out, f); err != nil { //nolint:contextcheck // export loads fonts without a request context
			return err
		}
	}
	fmt.Println(out)
	return nil
}

// runHeadlessAgent runs the agent on f.out, reporting its activity to stream,
// and returns the canonical design path. Its error is a cliexit.StatusError.
func runHeadlessAgent(ctx context.Context, f agentFlags, stream *agentStream) (string, error) {
	switch {
	case f.prompt == "":
		return "", cliexit.Misuse("agent", "a prompt is required: --prompt text, or text after --")
	case f.out == "":
		return "", cliexit.Misuse("agent", "--out is required")
	}
	request, images, err := agentRequestText(f)
	if err != nil {
		return "", cliexit.Misuse("agent", "%v", err)
	}
	provider, err := selectProvider(f.agent)
	if err != nil {
		return "", cliexit.Fail("agent", err)
	}
	out, err := filepath.Abs(f.out)
	if err != nil {
		return "", cliexit.Fail("agent", err)
	}
	if project, _ := projectOfDesign(docpath.Canonical(out)); project != nil {
		lock, err := projectlock.Acquire(project.Path, projectlock.Holder{Kind: projectlock.KindAgent})
		if err != nil {
			return "", cliexit.Fail("agent", err)
		}
		defer func() { _ = lock.Release() }()
	}
	if err := prepareAgentOutput(f.in, out, f.force); err != nil {
		return "", cliexit.Fail("agent", err)
	}
	out = docpath.Canonical(out)
	project, workDir := projectOfDesign(out)

	deny := toolhost.DenyPermission(func(p agent.Permission) { stream.notef("denied: %s; there is no one to ask", describeRequest(p)) })
	h := toolhost.NewHeadlessHost(project, deny)
	if _, err := h.OpenHeadless(out); err != nil { //nolint:contextcheck // the headless host manages its own turn contexts
		return "", cliexit.Fail("agent", err)
	}
	sockDir, err := os.MkdirTemp("", "blueline-")
	if err != nil {
		return "", cliexit.Fail("agent", err)
	}
	defer func() { _ = os.RemoveAll(sockDir) }()
	sock := filepath.Join(sockDir, "tools.sock")
	ln, err := toolbus.ServeSocket(h.Serve, sock)
	if err != nil {
		return "", cliexit.Fail("agent", err)
	}
	defer func() { _ = ln.Close() }()

	token, req, err := h.StartTurn(ctx, toolhost.TurnStart{
		Project: project, Design: out, System: h.Session(out).Doc.DesignSystemContext(), Libraries: h.Session(out).Doc.LibraryContexts(), WorkDir: workDir,
		Request: request, Images: images, Model: f.model, Effort: f.effort, Socket: sock,
		Permit:  func(_ context.Context, p agent.Permission) (agent.Decision, error) { return deny(p) },
		OnEvent: stream.event,
	})
	if err != nil {
		return "", cliexit.Fail("agent", err)
	}
	summary, runErr := provider.Run(ctx, req)
	h.EndTurn(token) //nolint:contextcheck // layout takes no context, and the turn's may already be cancelled
	// Edits are validated one by one, so what the agent did before stopping is
	// a valid design; keep it.
	if saveErr := h.SaveChanged(); saveErr != nil {
		return "", cliexit.Fail("agent", errors.Join(runErr, saveErr))
	}
	switch {
	case ctx.Err() != nil:
		stream.notef("interrupted; the changes made so far are saved in %s", out)
		return "", cliexit.StatusError(cliexit.Interrupted)
	case runErr != nil:
		// The stream, not stderr: an eval run keeps it in the run's log.
		errorreport.Capture(runErr, "agent", "cli")
		stream.notef("agent: %v\nThe changes made so far are saved in %s", runErr, out)
		return "", cliexit.StatusError(cliexit.Failed)
	}
	stream.summary(summary)
	return out, nil
}

// projectOfDesign finds the project a design belongs to and the folder an
// agent works in: a design anywhere in a folder's .blueline directory belongs
// to that folder's project. Any other design stands alone, and its own folder
// is the working directory. path must be canonical.
func projectOfDesign(path string) (project *projects.Project, workDir string) {
	root, ok := projects.RootOf(path)
	if !ok {
		return nil, filepath.Dir(path)
	}
	return &projects.Project{Name: filepath.Base(root), Path: root}, root
}
