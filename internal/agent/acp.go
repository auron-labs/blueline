// Package agent starts and drives the local agent CLIs a project can
// hand design work to: session lifecycle, permission prompts and event
// streams for each provider.
package agent

import (
	"blueline/internal/applog"
	"blueline/internal/buildinfo"
	"blueline/internal/toolspec"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/auron-labs/mygo/framework/logging"
	acp "github.com/caelis-labs/acp-go-sdk"
	"github.com/caelis-labs/acp-go-sdk/transport/stdio"
)

type agentACPClient struct {
	mu        sync.Mutex
	session   acp.SessionId
	text      strings.Builder
	cancel    context.CancelCauseFunc
	emit      func(Event)
	messageID string          // the message chunks currently belong to
	thinking  bool            // the latest update was a thought chunk
	ctx       context.Context //nolint:containedctx // the prompt's context; ends when the turn is stopped
	permit    Permit
	tools     []string // the Blueline tools this turn's agent was given
	paused    bool     // between turns of a kept session, when nothing is shown
	// calls are the tool calls this turn announced, by ID. Some agents (Devin)
	// ask permission with only the ID, so what the call is comes from here.
	calls map[acp.ToolCallId]acp.ToolCallUpdate
	// The agent reports cost as a session total; a turn's is the total less
	// what the session had spent when the turn began.
	lastCost, turnCostStart float64
	compacting              map[acp.CompactionId]bool // compactions already reported
}

// begin readies the client for a turn of a session that may have run others.
func (c *agentACPClient) begin(ctx context.Context, cancel context.CancelCauseFunc, req Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ctx, c.cancel, c.emit, c.permit, c.tools = ctx, cancel, req.OnEvent, req.Permit, req.Tools.Tools
	c.text.Reset()
	c.messageID, c.thinking, c.paused = "", false, false
	c.calls = map[acp.ToolCallId]acp.ToolCallUpdate{}
	c.turnCostStart = c.lastCost
}

// pause ignores the agent's updates until the next turn begins: a resumed or
// idle session may still report earlier work.
func (c *agentACPClient) pause() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.paused = true
}

func (c *agentACPClient) setSession(id acp.SessionId) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.session = id
}

func (c *agentACPClient) servedTools() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.tools
}

// turn is what the current turn's permission requests are decided with.
func (c *agentACPClient) turn() (context.Context, Permit) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.paused {
		return nil, nil // between turns there is no one to ask
	}
	return c.ctx, c.permit
}

func (c *agentACPClient) SessionUpdate(_ context.Context, notification acp.SessionNotification) error {
	slog.Debug("agent received", "update", applog.JSON{V: notification})
	c.mu.Lock()
	if c.paused || c.session == "" || notification.SessionId != c.session {
		c.mu.Unlock()
		return nil
	}
	emit := c.emit
	var events []Event
	update := notification.Update
	switch {
	case update.AgentMessageChunk != nil && update.AgentMessageChunk.Content.Text != nil:
		chunk := update.AgentMessageChunk
		text := chunk.Content.Text.Text
		if len(text) > summaryLimit-c.text.Len() {
			c.mu.Unlock()
			err := errors.New("agent response exceeds 1 MiB")
			c.cancel(err)
			return err
		}
		c.text.WriteString(text)
		id := ""
		if chunk.MessageId != nil {
			id = string(*chunk.MessageId)
		}
		events = append(events, Event{Text: text, NewMessage: id != c.messageID || c.thinking})
		c.messageID, c.thinking = id, false
	case update.AgentThoughtChunk != nil && update.AgentThoughtChunk.Content.Text != nil:
		events = append(events, Event{Text: update.AgentThoughtChunk.Content.Text.Text, NewMessage: !c.thinking, Thought: true})
		c.thinking = true
	case update.ToolCall != nil:
		c.thinking = false
		c.rememberCall(update.ToolCall)
		events = append(events, Event{Call: acpToolCall(update.ToolCall)})
	case update.ToolCallUpdate != nil:
		c.thinking = false
		events = append(events, Event{Call: acpToolCallUpdate(update.ToolCallUpdate)})
	case update.Plan != nil:
		events = append(events, Event{Plan: planEntries(update.Plan.Entries)})
	case update.PlanUpdate != nil && update.PlanUpdate.Plan.Items != nil:
		events = append(events, Event{Plan: planEntries(update.PlanUpdate.Plan.Items.Entries)})
	case update.PlanRemoved != nil:
		events = append(events, Event{Plan: []PlanEntry{}})
	case update.UsageUpdate != nil:
		events = append(events, Event{Usage: c.usage(update.UsageUpdate)})
	case update.Notice != nil:
		events = append(events, Event{Notice: acpNotice(update.Notice)})
	case update.CompactionUpdate != nil:
		if id := update.CompactionUpdate.CompactionId; !c.compacting[id] {
			if c.compacting == nil {
				c.compacting = map[acp.CompactionId]bool{}
			}
			c.compacting[id] = true
			events = append(events, Event{Notice: &Notice{Kind: NoticeCompacted}})
		}
	}
	c.mu.Unlock()
	if emit != nil {
		for _, event := range events {
			emit(event)
		}
	}
	return nil
}

// usage reports the context window and this turn's cost. Callers hold c.mu.
func (c *agentACPClient) usage(update *acp.SessionUsageUpdate) *Usage {
	usage := &Usage{ContextUsed: int64(update.Used), ContextSize: int64(update.Size)} //nolint:gosec // token counts are far below 2^63
	if update.Cost != nil {
		usage.Cost, usage.Currency = update.Cost.Amount-c.turnCostStart, update.Cost.Currency
		c.lastCost = update.Cost.Amount
	}
	return usage
}

func planEntries(entries []acp.PlanEntry) []PlanEntry {
	plan := make([]PlanEntry, 0, len(entries))
	for _, e := range entries {
		plan = append(plan, PlanEntry{Content: e.Content, Status: PlanStatus(e.Status)})
	}
	return plan
}

func acpNotice(n *acp.SessionUpdateNotice) *Notice {
	var kind NoticeKind
	switch n.Severity {
	case acp.NoticeSeverityInfo:
		kind = NoticeInfo
	case acp.NoticeSeverityWarning:
		kind = NoticeWarning
	case acp.NoticeSeverityError:
		kind = NoticeError
	default:
		kind = NoticeInfo
	}
	text := n.Title
	if n.Description != nil && *n.Description != "" {
		text += ": " + *n.Description
	}
	return &Notice{Kind: kind, Text: text}
}

// rememberCall keeps what a tool call announced, for a permission request that
// only names it. The programmatic name may be in the agent's own metadata.
func (c *agentACPClient) rememberCall(call *acp.SessionUpdateToolCall) {
	if c.calls == nil {
		return
	}
	announced := acp.ToolCallUpdate{Meta: call.Meta, Name: call.Name, Title: &call.Title, RawInput: call.RawInput, Content: call.Content, Locations: call.Locations}
	if call.Kind != "" {
		announced.Kind = &call.Kind
	}
	if announced.Name == nil {
		var name string
		if json.Unmarshal(call.Meta["cognition.ai/toolName"], &name) == nil && name != "" {
			announced.Name = &name
		}
	}
	c.calls[call.ToolCallId] = announced
}

// announcedCall fills what a permission request leaves out of its tool call
// from the call the agent announced under the same ID.
func (c *agentACPClient) announcedCall(call acp.ToolCallUpdate) acp.ToolCallUpdate {
	c.mu.Lock()
	defer c.mu.Unlock()
	announced, ok := c.calls[call.ToolCallId]
	if !ok {
		return call
	}
	if call.Name == nil {
		call.Name = announced.Name
	}
	if call.Title == nil {
		call.Title = announced.Title
	}
	if call.Kind == nil {
		call.Kind = announced.Kind
	}
	if call.RawInput == nil {
		call.RawInput = announced.RawInput
	}
	if call.Content == nil {
		call.Content = announced.Content
	}
	if call.Locations == nil {
		call.Locations = announced.Locations
	}
	if call.Meta == nil {
		call.Meta = announced.Meta
	}
	return call
}

func acpToolCall(call *acp.SessionUpdateToolCall) *Call {
	name := call.Title
	if call.Name != nil && *call.Name != "" {
		name = *call.Name
	}
	described := inputCall(call.RawInput)
	described.ID, described.Name = string(call.ToolCallId), name
	meta := claudeMeta(call.Meta)
	described.Parent, described.Subagent = meta.ParentToolUseID, isSubagentTool(meta.ToolName)
	described.Status, described.Error = acpStatus(call.Status, ToolRunning), acpFailure(call.Status, call.Content, call.RawOutput)
	described.Kind, described.Server = acpKind(meta.ToolName, call.Kind)
	described.Writes = writesWholeFile(meta.ToolName)
	described.Input = inputJSON(call.RawInput)
	describeResult(&described, call.Status, call.Content, call.Locations, call.RawOutput)
	return &described
}

func acpToolCallUpdate(update *acp.SessionToolCallUpdate) *Call {
	described := inputCall(update.RawInput)
	call := &described
	call.ID = string(update.ToolCallId)
	meta := claudeMeta(update.Meta)
	call.Parent = meta.ParentToolUseID
	var kind acp.ToolKind
	if update.Kind != nil {
		kind = *update.Kind
	}
	call.Kind, call.Server = acpKind(meta.ToolName, kind)
	call.Writes = writesWholeFile(meta.ToolName)
	call.Input = inputJSON(update.RawInput)
	if update.Name != nil {
		call.Name = *update.Name
	}
	if update.Title != nil && call.Description == "" {
		call.Description = *update.Title
	}
	var status acp.ToolCallStatus
	if update.Status != nil {
		status = *update.Status
		call.Status = acpStatus(status, "")
		call.Error = acpFailure(status, update.Content, update.RawOutput)
	}
	describeResult(call, status, update.Content, update.Locations, update.RawOutput)
	return call
}

// acpKind classifies a call by Claude Code's tool name when the agent reports
// it, and otherwise by the protocol's tool kind.
func acpKind(toolName string, kind acp.ToolKind) (Kind, string) {
	if k, server := classify(toolName); k != "" {
		return k, server
	}
	switch kind {
	case acp.ToolKindRead:
		return KindRead, ""
	case acp.ToolKindEdit, acp.ToolKindDelete, acp.ToolKindMove:
		return KindEdit, ""
	case acp.ToolKindSearch:
		return KindSearch, ""
	case acp.ToolKindExecute:
		return KindCommand, ""
	case acp.ToolKindFetch:
		return KindFetch, ""
	case acp.ToolKindThink, acp.ToolKindSwitchMode, acp.ToolKindOther:
	}
	return "", ""
}

// describeResult fills what a call's content, locations and raw output say
// about its file, diff, output and exit code. Terminal content is ignored:
// the client does not offer terminals.
func describeResult(call *Call, status acp.ToolCallStatus, content []acp.ToolCallContent, locations []acp.ToolCallLocation, rawOutput any) {
	var texts []string
	for _, c := range content {
		switch {
		case c.Diff != nil:
			oldText := ""
			if c.Diff.OldText != nil {
				oldText = *c.Diff.OldText
			}
			call.Diff, call.Added, call.Removed = lineDiff(oldText, c.Diff.NewText)
			if call.Detail == "" {
				call.Detail = filepath.Base(c.Diff.Path)
			}
		case c.Content != nil && c.Content.Content.Text != nil:
			texts = append(texts, c.Content.Content.Text.Text)
		}
	}
	if call.Detail == "" && len(locations) > 0 {
		call.Detail = filepath.Base(locations[0].Path)
	}
	output := strings.Join(texts, "\n")
	fields, _ := rawOutput.(map[string]any)
	if output == "" {
		output = rawOutputText(rawOutput)
	}
	if status != acp.ToolCallStatusFailed {
		call.Output = clip(output)
	}
	if call.Kind == KindCommand {
		for _, key := range []string{"exit_code", "exitCode"} {
			if code, ok := fields[key].(float64); ok && code == float64(int(code)) {
				exit := int(code)
				call.ExitCode = &exit
				break
			}
		}
	}
}

// rawOutputText is a raw output that is text, or an object holding the text
// in the field agents commonly use.
func rawOutputText(output any) string {
	if text, ok := output.(string); ok {
		return text
	}
	fields, _ := output.(map[string]any)
	for _, key := range []string{"output", "stdout", "content"} {
		if text, ok := fields[key].(string); ok {
			return text
		}
	}
	return ""
}

func acpStatus(status acp.ToolCallStatus, fallback Status) Status {
	switch status {
	case acp.ToolCallStatusCompleted:
		return ToolDone
	case acp.ToolCallStatusFailed:
		return ToolFailed
	case acp.ToolCallStatusInProgress, acp.ToolCallStatusPending:
		return ToolRunning
	}
	return fallback
}

func acpFailure(status acp.ToolCallStatus, content []acp.ToolCallContent, output any) string {
	if status != acp.ToolCallStatusFailed {
		return ""
	}
	var parts []string
	for _, c := range content {
		if c.Content != nil && c.Content.Content.Text != nil {
			parts = append(parts, c.Content.Content.Text.Text)
		}
	}
	if len(parts) == 0 && output != nil {
		if text, ok := output.(string); ok {
			parts = append(parts, text)
		} else if raw, err := json.Marshal(output); err == nil {
			parts = append(parts, string(raw))
		}
	}
	return clip(strings.Join(parts, "\n"))
}

// inputCall is a call described by its decoded arguments.
func inputCall(input any) Call {
	args, _ := input.(map[string]any)
	description, detail := describeArguments(args)
	prompt, _ := args["prompt"].(string)
	return Call{Description: description, Detail: detail, Prompt: strings.TrimSpace(prompt)}
}

// claudeCodeMeta is what Claude Code's ACP adapter reports about a tool call.
type claudeCodeMeta struct {
	ToolName        string `json:"toolName"`
	ParentToolUseID string `json:"parentToolUseId"` // the sub-agent call this call was made inside
}

func claudeMeta(meta map[string]json.RawMessage) (m claudeCodeMeta) {
	_ = json.Unmarshal(meta["claudeCode"], &m)
	return m
}

// DiagnosticError is a failed ACP run with the agent process's log output.
// Error includes the log for error reports; Err is the failure alone, which
// is what a person needs to read.
type DiagnosticError struct {
	Err         error
	Diagnostics string
}

func (e *DiagnosticError) Error() string { return e.Err.Error() + "\n" + e.Diagnostics }
func (e *DiagnosticError) Unwrap() error { return e.Err }

// shownLogLines is how much of the log's end Shown keeps.
const shownLogLines = 8

var ansiEscape = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

// Shown is the failure as a person reads it, its title on the first line.
// When the process exited by itself the end of its log follows, as that is
// where a CLI that would not run says why, such as an untrusted mise config
// in the project folder. Otherwise the log is the provider's routine output
// and only the failure shows.
func (e *DiagnosticError) Shown() string {
	if _, ok := errors.AsType[*exec.ExitError](e.Err); !ok {
		return e.Err.Error()
	}
	var lines []string
	for line := range strings.Lines(ansiEscape.ReplaceAllString(e.Diagnostics, "")) {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) == 0 {
		return e.Err.Error()
	}
	return e.Err.Error() + "\n" + strings.Join(lines[max(0, len(lines)-shownLogLines):], "\n")
}

// startACP launches the agent process. The process outlives ctx, so a
// cancelled prompt can be cancelled over the protocol before teardown;
// processCtx is the context it runs under. stop shuts the process down and
// annotates err, if any, with the provider and its diagnostics; ctx is the
// context of the turn that ends the process, which decides if it was stopped.
func startACP(ctx context.Context, client *agentACPClient, provider Provider, dir string) (process *stdio.ClientProcess, processCtx context.Context, stop func(context.Context, error) error, err error) {
	processCtx, stopProcess := context.WithCancel(context.WithoutCancel(ctx))
	var diagnostics cappedAgentLog
	process, err = stdio.StartClient(processCtx, client, stdio.Command{
		Executable: provider.executable,
		Args:       provider.args,
		Dir:        dir,
		Stderr:     &diagnostics,
		WaitDelay:  time.Second,
	}, acp.ConnectionOptions{
		// Tool results such as a document's style context travel in these frames.
		MaxFrameSize:         Limit * 8,
		MaxNotificationBytes: Limit * 8,
	})
	if err != nil {
		stopProcess()
		return nil, nil, nil, fmt.Errorf("start %s: %w", provider.Name, err)
	}
	stop = func(ctx context.Context, err error) error {
		defer stopProcess()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		cleanupErr := process.Shutdown(shutdownCtx) //nolint:contextcheck // shutdown must finish even after the turn's context is done
		// A completed turn may need forced process cleanup after the grace period.
		if errors.Is(cleanupErr, context.DeadlineExceeded) {
			cleanupErr = process.Close()
		}
		// The turn's outcome is already decided; a descendant the OS will not
		// let us signal must not turn a finished turn into a failure.
		if cleanupErr != nil {
			logging.ReportUnexpected(ctx, slog.Default(), "startACP", "agent", fmt.Errorf("agent: stopping %s: %w", provider.Name, cleanupErr))
		}
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		if err != nil {
			var rpcErr *acp.RequestError
			if errors.As(err, &rpcErr) && rpcErr.Code == -32000 {
				err = fmt.Errorf("sign in with this agent's CLI, then retry: %w", err)
			}
			err = fmt.Errorf("%s: %w", provider.Name, err)
			if text := strings.TrimSpace(diagnostics.String()); text != "" {
				err = &DiagnosticError{Err: err, Diagnostics: text}
			}
		}
		return err
	}
	return process, processCtx, stop, nil
}

func initializeACP(ctx context.Context, conn *acp.ClientSideConnection) (acp.InitializeResponse, error) {
	initialized, err := conn.Initialize(ctx, acp.InitializeRequest{
		ProtocolVersion: acp.ProtocolVersion(acp.WireProtocolVersion),
		ClientInfo:      &acp.Implementation{Name: toolspec.ServerName, Version: buildinfo.String()},
		ClientCapabilities: acp.ClientCapabilities{Session: &acp.ClientSessionCapabilities{
			Notices:    &acp.NoticeCapabilities{},
			Compaction: &acp.CompactionCapabilities{},
		}},
	})
	if err != nil {
		return initialized, fmt.Errorf("initialize ACP: %w", err)
	}
	if initialized.ProtocolVersion != acp.ProtocolVersion(acp.WireProtocolVersion) {
		return initialized, fmt.Errorf("unsupported ACP protocol version %d", initialized.ProtocolVersion)
	}
	return initialized, nil
}
