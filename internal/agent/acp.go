package agent

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	acp "github.com/caelis-labs/acp-go-sdk"
	"github.com/caelis-labs/acp-go-sdk/transport/stdio"
)

type agentACPClient struct {
	mu        sync.Mutex
	session   acp.SessionId
	text      strings.Builder
	cancel    context.CancelCauseFunc
	emit      func(Event)
	messageID string // the message chunks currently belong to
}

// RequestPermission allows Penpoc's own tools and refuses everything else
// until the panel can ask the user.
func (*agentACPClient) RequestPermission(_ context.Context, req acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	if isPenpocTool(req.ToolCall) {
		for _, option := range req.Options {
			if option.Kind == acp.PermissionOptionKindAllowOnce {
				return acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeSelected(option.OptionId)}, nil
			}
		}
	}
	return acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeCancelled()}, nil
}

// isPenpocTool recognises MCP calls to Penpoc's server by the `mcp__penpoc__`
// prefix agents give its tool names.
func isPenpocTool(call acp.ToolCallUpdate) bool {
	prefix := "mcp__" + toolServerName + "__"
	return call.Name != nil && strings.HasPrefix(*call.Name, prefix) || call.Title != nil && strings.HasPrefix(*call.Title, prefix)
}

func (c *agentACPClient) SessionUpdate(_ context.Context, notification acp.SessionNotification) error {
	c.mu.Lock()
	if c.session == "" || notification.SessionId != c.session {
		c.mu.Unlock()
		return nil
	}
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
		events = append(events, Event{Text: text, NewMessage: id != c.messageID})
		c.messageID = id
	case update.ToolCall != nil:
		events = append(events, Event{Call: acpToolCall(update.ToolCall)})
	case update.ToolCallUpdate != nil:
		events = append(events, Event{Call: acpToolCallUpdate(update.ToolCallUpdate)})
	}
	c.mu.Unlock()
	if c.emit != nil {
		for _, event := range events {
			c.emit(event)
		}
	}
	return nil
}

func acpToolCall(call *acp.SessionUpdateToolCall) *Call {
	name := call.Title
	if call.Name != nil && *call.Name != "" {
		name = *call.Name
	}
	return &Call{ID: string(call.ToolCallId), Name: name, Description: inputDescription(call.RawInput), Status: acpStatus(call.Status, ToolRunning), Error: acpFailure(call.Status, call.Content, call.RawOutput)}
}

func acpToolCallUpdate(update *acp.SessionToolCallUpdate) *Call {
	call := &Call{ID: string(update.ToolCallId), Description: inputDescription(update.RawInput)}
	if update.Name != nil {
		call.Name = *update.Name
	}
	if update.Status != nil {
		call.Status = acpStatus(*update.Status, "")
		call.Error = acpFailure(*update.Status, update.Content, update.RawOutput)
	}
	return call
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

// acpFailure explains a failed call from the text it returned.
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
	return clipError(strings.Join(parts, "\n"))
}

// inputDescription reads the `description` argument of a call's raw input.
func inputDescription(input any) string {
	args, ok := input.(map[string]any)
	if !ok {
		return ""
	}
	description, _ := args["description"].(string)
	return strings.TrimSpace(description)
}

// startACP launches the agent process. The process outlives ctx, so a
// cancelled prompt can be cancelled over the protocol before teardown;
// processCtx is the context it runs under. stop shuts the process down and
// annotates err, if any, with the provider and its diagnostics.
func startACP(ctx context.Context, client *agentACPClient, provider Provider, dir string) (process *stdio.ClientProcess, processCtx context.Context, stop func(error) error, err error) {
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
	stop = func(err error) error {
		defer stopProcess()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		cleanupErr := process.Shutdown(shutdownCtx)
		// A completed turn may need forced process cleanup after the grace period.
		if errors.Is(cleanupErr, context.DeadlineExceeded) {
			cleanupErr = process.Close()
		}
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		err = errors.Join(err, cleanupErr)
		if err != nil {
			var rpcErr *acp.RequestError
			if errors.As(err, &rpcErr) && rpcErr.Code == -32000 {
				err = fmt.Errorf("sign in with this agent's CLI, then retry: %w", err)
			}
			err = fmt.Errorf("%s: %w", provider.Name, err)
			if text := strings.TrimSpace(diagnostics.String()); text != "" {
				err = fmt.Errorf("%w\n%s", err, text)
			}
		}
		return err
	}
	return process, processCtx, stop, nil
}

func initializeACP(ctx context.Context, conn *acp.ClientSideConnection) (acp.InitializeResponse, error) {
	initialized, err := conn.Initialize(ctx, acp.InitializeRequest{
		ProtocolVersion: acp.ProtocolVersion(acp.WireProtocolVersion),
		ClientInfo:      &acp.Implementation{Name: "penpoc", Version: "dev"},
	})
	if err != nil {
		return initialized, fmt.Errorf("initialize ACP: %w", err)
	}
	if initialized.ProtocolVersion != acp.ProtocolVersion(acp.WireProtocolVersion) {
		return initialized, fmt.Errorf("unsupported ACP protocol version %d", initialized.ProtocolVersion)
	}
	return initialized, nil
}

func runACPAgent(ctx context.Context, provider Provider, req Request) (reply string, err error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	blocks := []acp.ContentBlock{acp.TextBlock(req.Prompt)}
	if req.Attachment != "" {
		data, format, err := readAgentImage(req.Attachment)
		if err != nil {
			return "", err
		}
		blocks = append(blocks, acp.ImageBlock(base64.StdEncoding.EncodeToString(data), "image/"+format))
	}

	promptCtx, cancelPrompt := context.WithCancelCause(ctx)
	defer cancelPrompt(nil)
	client := &agentACPClient{cancel: cancelPrompt, emit: req.OnEvent}
	process, processCtx, stop, err := startACP(ctx, client, provider, req.Dir)
	if err != nil {
		return "", err
	}
	defer func() { err = stop(err) }()

	connectCtx, cancelConnect := context.WithTimeout(ctx, 15*time.Second)
	defer cancelConnect()
	initialized, err := initializeACP(connectCtx, process.Connection)
	if err != nil {
		return "", err
	}
	if req.Attachment != "" && !initialized.AgentCapabilities.PromptCapabilities.Image {
		return "", errors.New("this agent does not support reference images; remove the attachment and retry")
	}
	session, err := process.Connection.NewSessionWithResponseHook(connectCtx, acp.NewSessionRequest{
		Cwd: req.Dir, McpServers: []acp.McpServer{req.Tools.acpServer(toolServerName)},
	}, func(_ context.Context, response acp.NewSessionResponse) error {
		if response.SessionId == "" {
			return errors.New("agent returned an empty session ID")
		}
		client.mu.Lock()
		client.session = response.SessionId
		client.mu.Unlock()
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("create ACP session: %w", err)
	}
	if session.Modes != nil {
		for _, mode := range session.Modes.AvailableModes {
			if mode.Id == "read-only" {
				if _, err := process.Connection.SetSessionMode(connectCtx, acp.SetSessionModeRequest{
					SessionId: session.SessionId, ModeId: mode.Id,
				}); err != nil {
					return "", fmt.Errorf("set ACP mode: %w", err)
				}
				break
			}
		}
	}
	if err := applyACPSelection(connectCtx, process.Connection, session.SessionId, session.ConfigOptions, req); err != nil {
		return "", err
	}
	cancelConnect()
	promptDone, cancelDone := make(chan struct{}), make(chan struct{})
	var cancelErr error
	go func() {
		defer close(cancelDone)
		select {
		case <-promptDone:
			return
		case <-promptCtx.Done():
		}
		// Drain the original prompt response; canceling its RPC context sends a different notification.
		cancelCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		cancelErr = process.Connection.Cancel(cancelCtx, acp.CancelNotification{SessionId: session.SessionId})
		if cancelErr == nil {
			select {
			case <-promptDone:
				return
			case <-cancelCtx.Done():
			}
		}
		cancelErr = errors.Join(cancelErr, process.Connection.Close())
	}()
	response, err := process.Connection.Prompt(processCtx, acp.PromptRequest{SessionId: session.SessionId, Prompt: blocks})
	close(promptDone)
	<-cancelDone
	if promptCtx.Err() != nil {
		return "", errors.Join(context.Cause(promptCtx), cancelErr)
	}
	if err != nil {
		return "", fmt.Errorf("ACP prompt: %w", err)
	}
	if response.StopReason != acp.StopReasonEndTurn {
		return "", fmt.Errorf("agent stopped with %q; no changes applied", response.StopReason)
	}
	client.mu.Lock()
	text := client.text.String()
	client.mu.Unlock()
	return strings.TrimSpace(text), nil
}
