// Package toolbus carries tool calls over a unix socket as newline-delimited
// frames: a tool_request from a client, answered by a tool_response, and
// control_request frames asking the owner about itself.
package toolbus

import (
	"blueline/internal/appdata"
	"blueline/internal/toolhost"
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"

	"github.com/auron-labs/mygo/framework/errorreport"
)

// request and response are the wire frames:
// {"type":"tool_request","data":{"client_id","project_root","request_id","name","payload"}}.
// A response with retry set means the call did not run and the owner should be
// found again.
type request struct {
	Type string `json:"type"`
	Data struct {
		ClientID    string          `json:"client_id"`
		ProjectRoot string          `json:"project_root,omitempty"`
		RequestID   int             `json:"request_id"`
		Name        string          `json:"name"`
		Payload     json.RawMessage `json:"payload"`
	} `json:"data"`
}

type response struct {
	Type string `json:"type"`
	Data struct {
		RequestID int             `json:"request_id"`
		Result    json.RawMessage `json:"result,omitempty"`
		Error     string          `json:"error,omitempty"`
		Retry     bool            `json:"retry,omitempty"`
	} `json:"data"`
}

// Handler runs one tool call. projectRoot is the project folder the client was
// started for, "" when it did not say. A handler that returns ErrRetry has not
// run the call.
type Handler func(clientID, projectRoot, name string, payload json.RawMessage) (json.RawMessage, error)

// ErrRetry is returned by a Handler, and by Call, when the owner did not run
// the call and the client should find the owner again.
var ErrRetry = errors.New("the tool host is changing owner; retry")

// HostHandler serves every call on h; a client's project root picks the project its project tools act on.
func HostHandler(h *toolhost.Host) Handler {
	return func(clientID, projectRoot, name string, payload json.RawMessage) (json.RawMessage, error) {
		return h.Serve(clientID, projectRoot, name, payload)
	}
}

// AppSocketPath is the running app's tool socket, ~/.blueline/socket/blueline.sock.
func AppSocketPath() (string, error) {
	dir, err := appdata.RuntimeDir()
	if err != nil {
		return "", fmt.Errorf("tool socket: %w", err)
	}
	return filepath.Join(dir, "socket", "blueline.sock"), nil
}

// ServeSocket listens on a private tool bus socket and answers tool_request
// frames until the listener is closed. It does not clear an existing file at
// sockPath; the shared socket is served through TryClaim.
func ServeSocket(h Handler, sockPath string) (net.Listener, error) {
	if err := os.MkdirAll(filepath.Dir(sockPath), 0o700); err != nil {
		return nil, fmt.Errorf("tool socket: %w", err)
	}
	ln, err := net.Listen("unix", sockPath) //nolint:noctx // the socket serves until the process exits; no request context bounds it
	if err != nil {
		return nil, fmt.Errorf("tool socket: %w", err)
	}
	serve(ln, h, nil)
	return ln, nil
}

// serve answers connections on ln in the background. A nil ctl leaves control
// frames unanswered.
func serve(ln net.Listener, h Handler, ctl *Control) {
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("serve", "toolbus")
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go handleConn(h, ctl, c)
		}
	}()
}

func handleConn(h Handler, ctl *Control, c net.Conn) {
	defer func() { _ = c.Close() }()
	defer errorreport.RecoverAndRepanicWithTags("handleConn", "toolbus")
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 4096), 8<<20)
	for sc.Scan() {
		var head struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(sc.Bytes(), &head); err != nil {
			continue
		}
		var out any
		var replied func()
		switch head.Type {
		case "tool_request":
			if resp := answerTool(h, sc.Bytes()); resp != nil {
				out = resp
			}
		case "control_request":
			if ctl != nil {
				if resp, after := answerControl(ctl, sc.Bytes()); resp != nil {
					out, replied = resp, after
				}
			}
		}
		if out == nil {
			continue
		}
		raw, err := json.Marshal(out)
		if err != nil {
			errorreport.Capture(fmt.Errorf("encode %s frame: %w", head.Type, err), "handleConn", "toolbus")
			return
		}
		_, err = c.Write(append(raw, '\n'))
		if replied != nil {
			replied()
		}
		if err != nil {
			return
		}
	}
}

func answerTool(h Handler, frame []byte) *response {
	var req request
	if err := json.Unmarshal(frame, &req); err != nil {
		return nil
	}
	var resp response
	resp.Type = "tool_response"
	resp.Data.RequestID = req.Data.RequestID
	var err error
	resp.Data.Result, err = h(req.Data.ClientID, req.Data.ProjectRoot, req.Data.Name, req.Data.Payload)
	switch {
	case errors.Is(err, ErrRetry):
		resp.Data.Retry = true
	case err != nil:
		resp.Data.Error = err.Error()
	}
	return &resp
}
