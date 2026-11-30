package agent

// Claude Code's `--output-format stream-json` prints one JSON event per line.
// Streamed text, thinking, tool calls and their results are reported; a `result` event
// ends the turn. Everything else is ignored.

import (
	"encoding/json"
	"errors"
	"strings"
)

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
	} `json:"message"`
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

// claudeTurn folds the events of one turn into activity and a closing message.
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
	case "stream_event":
		t.started = true
		t.stream(ev)
	case "assistant":
		t.started = true
		t.assistant(ev.Message.Content, ev.ParentToolUseID)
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

// toolCall is the running call a tool_use block starts, inside the sub-agent
// call parent if it has one.
func toolCall(block claudeBlock, parent string) Event {
	call := argumentCall(block.Input)
	call.ID, call.Name, call.Status, call.Parent = block.ID, block.Name, ToolRunning, parent
	call.Subagent = isSubagentTool(block.Name)
	return Event{Call: &call}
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
			t.report(toolCall(block, ev.ParentToolUseID))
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
				t.report(toolCall(block, parent))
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
			t.report(toolCall(block, ""))
		}
	}
	t.streamed = false
}

func (t *claudeTurn) toolResults(blocks []claudeBlock) {
	for _, block := range blocks {
		if block.Type != "tool_result" || block.ToolUseID == "" {
			continue
		}
		call := Call{ID: block.ToolUseID, Status: ToolDone}
		if block.IsError {
			call.Status, call.Error = ToolFailed, clipError(rawText(block.Content))
		}
		t.report(Event{Call: &call})
	}
}

func (t *claudeTurn) finish(ev claudeEvent) {
	t.done = true
	text := strings.TrimSpace(rawText(ev.Result))
	if ev.IsError || (ev.Subtype != "" && ev.Subtype != "success") {
		if text == "" {
			text = strings.TrimSpace(rawText(ev.Errors))
		}
		if text == "" {
			text = strings.ReplaceAll(ev.Subtype, "_", " ")
		}
		t.failure = errors.New(clipError(text))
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
