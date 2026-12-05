package agent

// Codex's `exec --json` prints one JSON event per line. Only agent messages,
// reasoning and MCP tool calls are reported; everything else is ignored.

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
)

type codexItem struct {
	ID        string          `json:"id"`
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Tool      string          `json:"tool"`
	Status    string          `json:"status"`
	Arguments json.RawMessage `json:"arguments"`
	Error     json.RawMessage `json:"error"`
	Result    struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	} `json:"result"`
}

type codexEvent struct {
	Type     string `json:"type"`
	ThreadID string `json:"thread_id"`
	Message  string `json:"message"`
	Error    *struct {
		Message string `json:"message"`
	} `json:"error"`
	Item codexItem `json:"item"`
}

// readCodexEvents decodes the event stream until it ends, reporting activity
// to emit and returning the failure messages Codex printed, for diagnostics,
// and the ID of the thread it ran in.
func readCodexEvents(r io.Reader, emit func(Event)) (failures []string, thread string, err error) {
	reader := bufio.NewReaderSize(r, 64<<10)
	for {
		line, err := readLine(reader, Limit*8)
		if len(line) > 0 {
			slog.Debug("agent received", "provider", "Codex", "line", string(line))
			var ev codexEvent
			if json.Unmarshal(line, &ev) == nil {
				if ev.Type == "thread.started" && ev.ThreadID != "" {
					thread = ev.ThreadID
				}
				if failure := ev.dispatch(emit); failure != "" {
					failures = append(failures, failure)
				}
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				err = nil
			}
			return failures, thread, err
		}
	}
}

func (ev codexEvent) dispatch(emit func(Event)) string {
	switch ev.Type {
	case "error":
		return ev.Message
	case "turn.failed":
		if ev.Error != nil {
			return ev.Error.Message
		}
	case "item.started", "item.completed":
		item := ev.Item
		switch item.Type {
		case "agent_message":
			if text := strings.TrimSpace(item.Text); text != "" {
				emit(Event{Text: text, NewMessage: true})
			}
		case "reasoning":
			// Reasoning arrives whole when it completes.
			if ev.Type == "item.completed" {
				emit(Event{Text: strings.TrimSpace(item.Text), NewMessage: true, Thought: true})
			}
		case "mcp_tool_call":
			call := argumentCall(item.Arguments)
			call.ID, call.Name, call.Status = item.ID, item.Tool, ToolRunning
			switch item.Status {
			case "completed":
				call.Status = ToolDone
			case "failed":
				call.Status = ToolFailed
				call.Error = clipError(item.failure())
			}
			emit(Event{Call: &call})
		}
	}
	return ""
}

func (item codexItem) failure() string {
	var object struct {
		Message string `json:"message"`
	}
	var text string
	switch {
	case json.Unmarshal(item.Error, &object) == nil && object.Message != "":
		return object.Message
	case json.Unmarshal(item.Error, &text) == nil && text != "":
		return text
	}
	var parts []string
	for _, content := range item.Result.Content {
		if content.Text != "" {
			parts = append(parts, content.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// argumentCall is a call described by its JSON arguments.
func argumentCall(raw json.RawMessage) Call {
	var args map[string]any
	_ = json.Unmarshal(raw, &args)
	return inputCall(args)
}

func readLine(r *bufio.Reader, limit int) ([]byte, error) {
	var line []byte
	for {
		part, prefix, err := r.ReadLine()
		if len(line) < limit {
			line = append(line, part[:min(len(part), limit-len(line))]...)
		}
		if err != nil {
			return line, fmt.Errorf("read codex event: %w", err)
		}
		if !prefix {
			return line, nil
		}
	}
}
