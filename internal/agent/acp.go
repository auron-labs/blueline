package agent

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	acp "github.com/caelis-labs/acp-go-sdk"
	"github.com/caelis-labs/acp-go-sdk/transport/stdio"

	"penpoc/internal/errreport"
)

type agentACPClient struct {
	mu        sync.Mutex
	session   acp.SessionId
	text      strings.Builder
	cancel    context.CancelCauseFunc
	emit      func(Event)
	messageID string          // the message chunks currently belong to
	ctx       context.Context // the prompt's; ends when the turn is stopped
	permit    Permit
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

// DiagnosticError is a failed ACP run with the agent process's log output.
// Error includes the log for error reports; Err is the failure alone, which
// is what a person needs to read.
type DiagnosticError struct {
	Err         error
	Diagnostics string
}

func (e *DiagnosticError) Error() string { return e.Err.Error() + "\n" + e.Diagnostics }
func (e *DiagnosticError) Unwrap() error { return e.Err }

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
		// The turn's outcome is already decided; a descendant the OS will not
		// let us signal must not turn a finished turn into a failure.
		if cleanupErr != nil {
			log.Printf("agent: stopping %s: %v", provider.Name, cleanupErr)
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
	for _, image := range req.Images {
		data, format, err := readAgentImage(image)
		if err != nil {
			return "", err
		}
		blocks = append(blocks, acp.ImageBlock(base64.StdEncoding.EncodeToString(data), "image/"+format))
	}

	promptCtx, cancelPrompt := context.WithCancelCause(ctx)
	defer cancelPrompt(nil)
	client := &agentACPClient{cancel: cancelPrompt, emit: req.OnEvent, ctx: promptCtx, permit: req.Permit}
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
	if len(req.Images) > 0 && !initialized.AgentCapabilities.PromptCapabilities.Image {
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
		defer errreport.Recover()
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
