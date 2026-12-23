package agent

// Claude Code's `--output-format stream-json` prints one JSON event per line.
// Streamed text, thinking, tool calls and their results are reported; a `result` event
// ends the turn unless background tasks are still running. Everything else is ignored.

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// bashExitCode matches the CLI's error text for a command that exited non-zero.
var bashExitCode = regexp.MustCompile(`^Exit code (\d+)`)

type claudeUsage struct {
	InputTokens              int64 `json:"input_tokens"`
	CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
	OutputTokens             int64 `json:"output_tokens"`
}

// input is every token the model read, cached or not.
func (u claudeUsage) input() int64 {
	return u.InputTokens + u.CacheCreationInputTokens + u.CacheReadInputTokens
}

type claudeBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
	Content   json.RawMessage `json:"content"`
}

type claudeEvent struct {
	Type      string          `json:"type"`
	Subtype   string          `json:"subtype"`
	SessionID string          `json:"session_id"`
	RequestID string          `json:"request_id"`
	IsError   bool            `json:"is_error"`
	Result    json.RawMessage `json:"result"`
	Errors    json.RawMessage `json:"errors"`
	Message   struct {
		Content []claudeBlock `json:"content"`
		Usage   *claudeUsage  `json:"usage"`
	} `json:"message"`
	CompactMetadata struct {
		Trigger   string `json:"trigger"`
		PreTokens int64  `json:"pre_tokens"`
	} `json:"compact_metadata"`
	Attempt      int          `json:"attempt"`
	MaxRetries   int          `json:"max_retries"`
	RetryDelayMS float64      `json:"retry_delay_ms"`
	ErrorStatus  int          `json:"error_status"`
	Usage        *claudeUsage `json:"usage"`
	TotalCostUSD *float64     `json:"total_cost_usd"`
	ModelUsage   map[string]struct {
		ContextWindow int64 `json:"contextWindow"`
	} `json:"modelUsage"`
	Event struct {
		Type         string      `json:"type"`
		ContentBlock claudeBlock `json:"content_block"`
		Delta        struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			Thinking string `json:"thinking"`
		} `json:"delta"`
	} `json:"event"`
	// ParentToolUseID is the sub-agent call a message was produced inside.
	ParentToolUseID string `json:"parent_tool_use_id"`
}

// claudeTaskEvent is a task_* or background_tasks_changed event: a task the
// CLI runs, such as a sub-agent, and whether it runs in the background.
type claudeTaskEvent struct {
	Subtype        string `json:"subtype"`
	TaskID         string `json:"task_id"`
	ToolUseID      string `json:"tool_use_id"`
	IsBackgrounded bool   `json:"is_backgrounded"`
	Status         string `json:"status"`
	Summary        string `json:"summary"`
	Patch          struct {
		IsBackgrounded bool `json:"is_backgrounded"`
	} `json:"patch"`
	Tasks []struct {
		Ambient bool `json:"ambient"`
	} `json:"tasks"`
}

// claudeTurn folds the events of one turn into activity and a closing message.
// Work the agent sent to the background belongs to the turn: the CLI answers
// it with turns of its own, and the turn ends with the first result that
// leaves no background task running.
type claudeTurn struct {
	emit      func(Event)
	refuse    func(requestID string) // answers a control request of the CLI's, if set
	sessionID string                 // the session the CLI reported
	started   bool                   // the CLI has reported anything for this turn
	newBlock  bool                   // the next streamed text or thinking starts a new block
	streamed  bool                   // text or thinking of the message in progress was already reported
	last      string                 // text of the latest assistant message
	reply     string
	failure   error
	done      bool
	tools     map[string]string // tool name by call ID, to read each result
	priorCost float64           // the CLI's running cost total before this turn
	totalCost float64           // the running total the result reported
	tokens    claudeUsage       // the token use of the turn's results so far
	taskCalls map[string]string // the call that started each task, by task ID
	moved     map[string]bool   // calls whose work went to the background
	running   int               // background tasks the CLI reports running, ambient ones aside
}

// handle applies one line of output and reports whether the turn has ended.
func (t *claudeTurn) handle(line []byte) bool {
	var ev claudeEvent
	if json.Unmarshal(line, &ev) != nil {
		return false
	}
	switch ev.Type {
	case "system":
		if ev.Subtype == "init" && ev.SessionID != "" {
			t.sessionID = ev.SessionID
		}
		t.systemNotice(ev)
		t.task(ev.Subtype, line)
	case "stream_event":
		t.started = true
		t.stream(ev)
	case "assistant":
		t.started = true
		t.assistant(ev.Message.Content, ev.ParentToolUseID)
		if u := ev.Message.Usage; u != nil && ev.ParentToolUseID == "" {
			t.report(Event{Usage: &Usage{ContextUsed: u.input()}})
		}
	case "user":
		t.started = true
		t.toolResults(ev.Message.Content)
	case "control_request":
		if t.refuse != nil && ev.RequestID != "" {
			t.refuse(ev.RequestID)
		}
	case "result":
		t.started = true
		t.finish(ev)
	}
	return t.done
}

func (t *claudeTurn) report(e Event) {
	if t.emit != nil {
		t.emit(e)
	}
}

// systemNotice reports the CLI's compaction and API retry notices.
func (t *claudeTurn) systemNotice(ev claudeEvent) {
	switch ev.Subtype {
	case "compact_boundary":
		t.report(Event{Notice: &Notice{Kind: NoticeCompacted}})
	case "api_retry":
		reason := "Request failed"
		switch ev.ErrorStatus {
		case 429:
			reason = "Rate limited"
		case 529:
			reason = "Overloaded"
		}
		text := fmt.Sprintf("%s, retry %d of %d in %ds", reason, ev.Attempt, ev.MaxRetries, int(math.Round(ev.RetryDelayMS/1000)))
		t.report(Event{Notice: &Notice{Kind: NoticeRetry, Text: text}})
	}
}

// task follows the CLI's tasks: which of the turn's calls went to the
// background, how they ended, and how many background tasks still run.
func (t *claudeTurn) task(subtype string, line []byte) {
	if !strings.HasPrefix(subtype, "task_") && subtype != "background_tasks_changed" {
		return
	}
	var ev claudeTaskEvent
	if json.Unmarshal(line, &ev) != nil {
		return
	}
	switch ev.Subtype {
	case "task_started":
		if t.taskCalls == nil {
			t.taskCalls = map[string]string{}
		}
		t.taskCalls[ev.TaskID] = ev.ToolUseID
		if ev.IsBackgrounded {
			t.toBackground(ev.ToolUseID)
		}
	case "task_updated":
		if ev.Patch.IsBackgrounded {
			t.toBackground(t.taskCalls[ev.TaskID])
		}
	case "task_notification":
		t.taskEnded(ev)
	case "background_tasks_changed":
		t.running = 0
		for _, task := range ev.Tasks {
			if !task.Ambient {
				t.running++
			}
		}
	}
}

// toBackground marks the turn's call id as running in the background. Its
// tool result only says so; the task's notification reports how it ended.
func (t *claudeTurn) toBackground(id string) {
	if _, ok := t.tools[id]; !ok {
		return
	}
	if t.moved == nil {
		t.moved = map[string]bool{}
	}
	t.moved[id] = true
	t.report(Event{Call: &Call{ID: id, Status: ToolRunning, Background: true}})
}

// taskEnded reports how a background call of the turn ended. A stopped task
// stays running until the turn ends, which shows it as stopped.
func (t *claudeTurn) taskEnded(ev claudeTaskEvent) {
	id := ev.ToolUseID
	if id == "" {
		id = t.taskCalls[ev.TaskID]
	}
	if !t.moved[id] {
		return
	}
	call := Call{ID: id}
	switch ev.Status {
	case "completed":
		call.Status, call.Output = ToolDone, clip(ev.Summary)
	case "failed":
		call.Status, call.Error = ToolFailed, clip(ev.Summary)
		if call.Error == "" {
			call.Error = "Failed"
		}
	default:
		return
	}
	t.report(Event{Call: &call})
}

// toolUse reports the running call a tool_use block starts, inside the
// sub-agent call parent if it has one. TodoWrite is the agent's plan, not a call.
func (t *claudeTurn) toolUse(block claudeBlock, parent string) {
	if t.tools == nil {
		t.tools = map[string]string{}
	}
	t.tools[block.ID] = block.Name
	if block.Name == "TodoWrite" {
		if parent == "" && len(block.Input) > 0 {
			t.report(Event{Plan: todoPlan(block.Input)})
		}
		return
	}
	var args map[string]any
	_ = json.Unmarshal(block.Input, &args)
	call := inputCall(args)
	call.ID, call.Name, call.Status, call.Parent = block.ID, block.Name, ToolRunning, parent
	call.Subagent = isSubagentTool(block.Name)
	call.Kind, call.Server = classify(block.Name)
	call.Writes = writesWholeFile(block.Name)
	call.Input = inputJSON(args)
	call.Diff, call.Added, call.Removed = editDiff(block.Name, args)
	t.report(Event{Call: &call})
}

// todoPlan reads a TodoWrite input as a plan. It is never nil, so an empty
// list clears the plan.
func todoPlan(input json.RawMessage) []PlanEntry {
	var in struct {
		Todos []struct {
			Content string `json:"content"`
			Status  string `json:"status"`
		} `json:"todos"`
	}
	_ = json.Unmarshal(input, &in)
	plan := make([]PlanEntry, 0, len(in.Todos))
	for _, todo := range in.Todos {
		plan = append(plan, PlanEntry{Content: todo.Content, Status: PlanStatus(todo.Status)})
	}
	return plan
}

// editDiff derives the file change an edit tool's arguments describe.
func editDiff(tool string, args map[string]any) (diff string, added, removed int) {
	str := func(m map[string]any, key string) string { s, _ := m[key].(string); return s }
	switch tool {
	case "Edit":
		return lineDiff(str(args, "old_string"), str(args, "new_string"))
	case "Write":
		return lineDiff("", str(args, "content"))
	case "NotebookEdit":
		return lineDiff(str(args, "old_source"), str(args, "new_source"))
	case "MultiEdit":
		var oldText, newText []string
		edits, _ := args["edits"].([]any)
		for _, e := range edits {
			edit, _ := e.(map[string]any)
			oldText, newText = append(oldText, str(edit, "old_string")), append(newText, str(edit, "new_string"))
		}
		return lineDiff(strings.Join(oldText, "\n"), strings.Join(newText, "\n"))
	}
	return "", 0, 0
}

// stream reports the calls of a streamed message. A sub-agent's own text and
// thinking are not shown: its calls are.
func (t *claudeTurn) stream(ev claudeEvent) {
	sub := ev.ParentToolUseID != ""
	switch ev.Event.Type {
	case "message_start":
		if !sub {
			t.streamed = false
		}
	case "content_block_start":
		block := ev.Event.ContentBlock
		switch {
		case block.Type == "tool_use":
			t.toolUse(block, ev.ParentToolUseID)
		case !sub && block.Type == "thinking":
			// Models may stream no thinking text; the empty thought still shows the agent is thinking.
			t.report(Event{NewMessage: true, Thought: true})
			t.newBlock, t.streamed = false, true
		case !sub && block.Type == "text":
			t.newBlock = true
		}
	case "content_block_delta":
		if sub {
			return
		}
		delta := ev.Event.Delta
		switch {
		case delta.Type == "text_delta" && delta.Text != "":
			t.report(Event{Text: delta.Text, NewMessage: t.newBlock})
		case delta.Type == "thinking_delta" && delta.Thinking != "":
			t.report(Event{Text: delta.Thinking, NewMessage: t.newBlock, Thought: true})
		default:
			return
		}
		t.newBlock, t.streamed = false, true
	}
}

func (t *claudeTurn) assistant(blocks []claudeBlock, parent string) {
	if parent != "" {
		for _, block := range blocks {
			if block.Type == "tool_use" {
				t.toolUse(block, parent)
			}
		}
		return
	}
	for _, block := range blocks {
		switch block.Type {
		case "text":
			text := strings.TrimSpace(block.Text)
			if text == "" {
				continue
			}
			t.last = text
			if !t.streamed {
				t.report(Event{Text: text, NewMessage: true})
			}
		case "thinking":
			if !t.streamed {
				t.report(Event{Text: strings.TrimSpace(block.Thinking), NewMessage: true, Thought: true})
			}
		case "tool_use":
			t.toolUse(block, "")
		}
	}
	t.streamed = false
}

func (t *claudeTurn) toolResults(blocks []claudeBlock) {
	for _, block := range blocks {
		if block.Type != "tool_result" || block.ToolUseID == "" || t.moved[block.ToolUseID] {
			continue
		}
		tool := t.tools[block.ToolUseID]
		if tool == "TodoWrite" {
			continue
		}
		call := Call{ID: block.ToolUseID, Status: ToolDone}
		text := rawText(block.Content)
		if block.IsError {
			call.Status, call.Error = ToolFailed, clip(text)
			if m := bashExitCode.FindStringSubmatch(text); tool == "Bash" && m != nil {
				code, _ := strconv.Atoi(m[1])
				call.ExitCode = &code
			}
		} else {
			call.Output = clip(text)
		}
		t.report(Event{Call: &call})
	}
}

// resultUsage is the token use of the turn's results so far and, from the
// CLI's process-wide cost total, the turn's cost.
func (t *claudeTurn) resultUsage(ev claudeEvent) *Usage {
	if ev.Usage == nil && ev.TotalCostUSD == nil {
		return nil
	}
	u := &Usage{}
	if ev.Usage != nil {
		t.tokens.InputTokens += ev.Usage.input()
		t.tokens.OutputTokens += ev.Usage.OutputTokens
		u.InputTokens, u.OutputTokens = t.tokens.InputTokens, t.tokens.OutputTokens
	}
	for _, m := range ev.ModelUsage {
		u.ContextSize = max(u.ContextSize, m.ContextWindow)
	}
	if ev.TotalCostUSD != nil {
		t.totalCost = *ev.TotalCostUSD
		u.Cost, u.Currency = t.totalCost-t.priorCost, "USD"
		if u.Cost < 0 { // the CLI's total restarted, e.g. after /clear
			u.Cost = t.totalCost
		}
	}
	return u
}

// finish takes a result as the turn's outcome. While background tasks run,
// a later result replaces it.
func (t *claudeTurn) finish(ev claudeEvent) {
	t.done, t.failure, t.reply = t.running == 0, nil, ""
	if u := t.resultUsage(ev); u != nil {
		t.report(Event{Usage: u})
	}
	text := strings.TrimSpace(rawText(ev.Result))
	if ev.IsError || (ev.Subtype != "" && ev.Subtype != "success") {
		if text == "" {
			text = strings.TrimSpace(rawText(ev.Errors))
		}
		if text == "" {
			text = strings.ReplaceAll(ev.Subtype, "_", " ")
		}
		t.failure = errors.New(clip(text))
		return
	}
	if text == "" {
		text = t.last
	}
	if len(text) > summaryLimit {
		t.failure = errors.New("agent response exceeds 1 MiB")
		return
	}
	t.reply = text
}

// rawText reads a JSON string, or the text of a list of content blocks or
// strings, as one string.
func rawText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var parts []json.RawMessage
	if json.Unmarshal(raw, &parts) != nil {
		return ""
	}
	var out []string
	for _, part := range parts {
		var block claudeBlock
		if json.Unmarshal(part, &block) == nil && block.Text != "" {
			out = append(out, block.Text)
		} else if s := rawText(part); s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, "\n")
}
