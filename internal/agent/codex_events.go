package agent

// Codex's `exec --json` prints one JSON event per line. Messages, reasoning,
// tool calls, the todo list, warnings and token usage are reported; everything
// else is ignored.

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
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
	Server           string `json:"server"`
	Command          string `json:"command"`
	AggregatedOutput string `json:"aggregated_output"`
	ExitCode         *int   `json:"exit_code"`
	Query            string `json:"query"`
	Prompt           string `json:"prompt"`
	Message          string `json:"message"`
	Changes          []struct {
		Path string `json:"path"`
		Kind string `json:"kind"`
	} `json:"changes"`
	Items []struct {
		Text      string `json:"text"`
		Completed bool   `json:"completed"`
	} `json:"items"`
}

type codexEvent struct {
	Type     string `json:"type"`
	ThreadID string `json:"thread_id"`
	Message  string `json:"message"`
	Error    *struct {
		Message string `json:"message"`
	} `json:"error"`
	Usage *struct {
		InputTokens  int64 `json:"input_tokens"`
		OutputTokens int64 `json:"output_tokens"`
	} `json:"usage"`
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
	case "turn.completed":
		// Codex's input_tokens already include the cached ones.
		if ev.Usage != nil {
			emit(Event{Usage: &Usage{InputTokens: ev.Usage.InputTokens, OutputTokens: ev.Usage.OutputTokens}})
		}
	case "item.started", "item.updated", "item.completed":
		ev.Item.emit(ev.Type, emit)
	}
	return ""
}

// emit reports an item. Updates carry the same data as a start, so they are
// handled alike; text items arrive whole and are not repeated on update.
func (item codexItem) emit(eventType string, emit func(Event)) {
	switch item.Type {
	case "agent_message":
		if text := strings.TrimSpace(item.Text); text != "" && eventType != "item.updated" {
			emit(Event{Text: text, NewMessage: true})
		}
	case "reasoning":
		// Reasoning arrives whole when it completes.
		if eventType == "item.completed" {
			emit(Event{Text: strings.TrimSpace(item.Text), NewMessage: true, Thought: true})
		}
	case "mcp_tool_call":
		call := argumentCall(item.Arguments)
		call.ID, call.Name, call.Status = item.ID, item.Tool, item.callStatus()
		call.Kind, call.Server = mcpKind(item.Server)
		call.Input = inputJSON(item.Arguments)
		call.Output = clip(item.resultText())
		if call.Status == ToolFailed {
			call.Error = clip(item.failure())
		}
		emit(Event{Call: &call})
	case "command_execution":
		_, detail := describeArguments(map[string]any{"command": item.Command})
		call := Call{
			ID: item.ID, Name: item.Type, Kind: KindCommand, Detail: detail, Status: item.callStatus(),
			Output: clip(item.AggregatedOutput), ExitCode: item.ExitCode,
		}
		if item.ExitCode != nil && *item.ExitCode != 0 {
			call.Status = ToolFailed
		}
		emit(Event{Call: &call})
	case "file_change":
		call := Call{ID: item.ID, Name: item.Type, Kind: KindEdit, Status: item.callStatus()}
		listing := make([]string, 0, len(item.Changes))
		call.Writes = len(item.Changes) > 0
		for _, change := range item.Changes {
			listing = append(listing, change.Kind+" "+change.Path)
			call.Writes = call.Writes && change.Kind == "add"
		}
		call.Output = clip(strings.Join(listing, "\n"))
		if len(item.Changes) > 0 {
			call.Detail = filepath.Base(item.Changes[0].Path)
		}
		emit(Event{Call: &call})
	case "web_search":
		// A search carries no status: its completion is the only sign it finished.
		status := item.callStatus()
		if eventType == "item.completed" && item.Status == "" {
			status = ToolDone
		}
		emit(Event{Call: &Call{ID: item.ID, Name: item.Type, Kind: KindWeb, Detail: strings.TrimSpace(item.Query), Status: status}})
	case "todo_list":
		plan := make([]PlanEntry, len(item.Items))
		active := false
		for i, entry := range item.Items {
			plan[i] = PlanEntry{Content: entry.Text, Status: PlanPending}
			switch {
			case entry.Completed:
				plan[i].Status = PlanDone
			case !active:
				plan[i].Status, active = PlanActive, true
			}
		}
		emit(Event{Plan: plan})
	case "collab_tool_call":
		if item.Tool != "spawn_agent" {
			return
		}
		label, _, _ := strings.Cut(strings.TrimSpace(item.Prompt), "\n")
		emit(Event{Call: &Call{
			ID: item.ID, Name: item.Tool, Description: clip(label), Subagent: true,
			Prompt: strings.TrimSpace(item.Prompt), Status: item.callStatus(),
		}})
	case "error":
		emit(Event{Notice: &Notice{Kind: NoticeWarning, Text: item.Message}})
	}
}

// callStatus maps a Codex item status; a declined command counts as failed.
func (item codexItem) callStatus() Status {
	switch item.Status {
	case "completed":
		return ToolDone
	case "failed", "declined":
		return ToolFailed
	}
	return ToolRunning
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
	return item.resultText()
}

func (item codexItem) resultText() string {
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
