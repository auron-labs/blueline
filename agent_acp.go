package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	acp "github.com/caelis-labs/acp-go-sdk"
	"github.com/caelis-labs/acp-go-sdk/transport/stdio"
)

type agentACPClient struct {
	mu      sync.Mutex
	session acp.SessionId
	text    strings.Builder
	cancel  context.CancelCauseFunc
}

func (*agentACPClient) RequestPermission(context.Context, acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	return acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeCancelled()}, nil
}

func (c *agentACPClient) SessionUpdate(_ context.Context, notification acp.SessionNotification) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	chunk := notification.Update.AgentMessageChunk
	if c.session == "" || notification.SessionId != c.session || chunk == nil || chunk.Content.Text == nil {
		return nil
	}
	text := chunk.Content.Text.Text
	if len(text) > agentLimit*2-c.text.Len() {
		err := errors.New("agent response exceeds 32 MiB")
		c.cancel(err)
		return err
	}
	c.text.WriteString(text)
	return nil
}

func runACPAgent(ctx context.Context, provider agentProvider, prompt, attachment string) (reply agentReply, err error) {
	if err := ctx.Err(); err != nil {
		return reply, err
	}
	blocks := []acp.ContentBlock{acp.TextBlock(prompt + "\nReturn only the JSON object, without Markdown or commentary.")}
	if attachment != "" {
		data, format, err := readAgentImage(attachment)
		if err != nil {
			return reply, err
		}
		blocks = append(blocks, acp.ImageBlock(base64.StdEncoding.EncodeToString(data), "image/"+format))
	}
	dir, err := os.MkdirTemp("", "penpoc-agent-")
	if err != nil {
		return reply, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()

	// Own the process separately so cancellation can send session/cancel before teardown.
	processCtx, stopProcess := context.WithCancel(context.WithoutCancel(ctx))
	defer stopProcess()
	promptCtx, cancelPrompt := context.WithCancelCause(ctx)
	defer cancelPrompt(nil)
	client := &agentACPClient{cancel: cancelPrompt}
	var diagnostics cappedAgentLog
	process, err := stdio.StartClient(processCtx, client, stdio.Command{
		Executable: provider.executable,
		Args:       provider.args,
		Dir:        dir,
		Stderr:     &diagnostics,
		WaitDelay:  time.Second,
	}, acp.ConnectionOptions{
		// The response envelope and ACP string encoding add overhead to the document budget.
		MaxFrameSize:         agentLimit * 8,
		MaxNotificationBytes: agentLimit * 8,
	})
	if err != nil {
		return reply, fmt.Errorf("start %s: %w", provider.name, err)
	}
	defer func() {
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
			err = fmt.Errorf("%s: %w", provider.name, err)
			if text := strings.TrimSpace(diagnostics.String()); text != "" {
				err = fmt.Errorf("%w\n%s", err, text)
			}
		}
	}()

	connectCtx, cancelConnect := context.WithTimeout(ctx, 15*time.Second)
	defer cancelConnect()
	initialized, err := process.Connection.Initialize(connectCtx, acp.InitializeRequest{
		ProtocolVersion: acp.ProtocolVersion(acp.WireProtocolVersion),
		ClientInfo:      &acp.Implementation{Name: "penpoc", Version: "dev"},
	})
	if err != nil {
		return reply, fmt.Errorf("initialize ACP: %w", err)
	}
	if initialized.ProtocolVersion != acp.ProtocolVersion(acp.WireProtocolVersion) {
		return reply, fmt.Errorf("unsupported ACP protocol version %d", initialized.ProtocolVersion)
	}
	if attachment != "" && !initialized.AgentCapabilities.PromptCapabilities.Image {
		return reply, errors.New("this agent does not support reference images; remove the attachment and retry")
	}
	session, err := process.Connection.NewSessionWithResponseHook(connectCtx, acp.NewSessionRequest{
		Cwd: dir, McpServers: []acp.McpServer{},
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
		return reply, fmt.Errorf("create ACP session: %w", err)
	}
	if session.Modes != nil {
		for _, mode := range session.Modes.AvailableModes {
			if mode.Id == "read-only" || mode.Id == "plan" {
				if _, err := process.Connection.SetSessionMode(connectCtx, acp.SetSessionModeRequest{
					SessionId: session.SessionId, ModeId: mode.Id,
				}); err != nil {
					return reply, fmt.Errorf("set ACP mode: %w", err)
				}
				break
			}
		}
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
		return reply, errors.Join(context.Cause(promptCtx), cancelErr)
	}
	if err != nil {
		return reply, fmt.Errorf("ACP prompt: %w", err)
	}
	if response.StopReason != acp.StopReasonEndTurn {
		return reply, fmt.Errorf("agent stopped with %q; no changes applied", response.StopReason)
	}
	client.mu.Lock()
	text := client.text.String()
	client.mu.Unlock()
	return decodeAgentReply([]byte(text), dir)
}
