package tools

// socket.go: the tool bus. A unix socket serves newline-delimited
// tool_request frames.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"maquette/internal/errreport"
	"net"
	"os"
	"path/filepath"
)

// toolRequest/toolResponse are the wire frames:
// {"type":"tool_request","data":{"client_id","request_id","name","payload"}}.
type toolRequest struct {
	Type string `json:"type"`
	Data struct {
		ClientID  string          `json:"client_id"`
		RequestID int             `json:"request_id"`
		Name      string          `json:"name"`
		Payload   json.RawMessage `json:"payload"`
	} `json:"data"`
}

type toolResponse struct {
	Type string `json:"type"`
	Data struct {
		RequestID int    `json:"request_id"`
		Result    any    `json:"result,omitempty"`
		Error     string `json:"error,omitempty"`
	} `json:"data"`
}

// AppSocketPath is the running app's tool socket, ~/.maquette/socket/maquette.sock.
func AppSocketPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".maquette", "socket", "maquette.sock")
}

// ServeSocket listens on the tool bus socket and answers
// tool_request frames until the app exits.
func ServeSocket(h *Host, sockPath string) (net.Listener, error) {
	if err := os.MkdirAll(filepath.Dir(sockPath), 0o700); err != nil {
		return nil, fmt.Errorf("tool socket: %w", err)
	}
	// A socket left by an earlier run would make Listen fail.
	_ = os.Remove(sockPath)
	ln, err := net.Listen("unix", sockPath) //nolint:noctx // the socket serves until the process exits; no request context bounds it
	if err != nil {
		return nil, fmt.Errorf("tool socket: %w", err)
	}
	go func() {
		defer errreport.Recover()
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go handleToolConn(h, c)
		}
	}()
	return ln, nil
}

func handleToolConn(h *Host, c net.Conn) {
	defer func() { _ = c.Close() }()
	defer errreport.Recover()
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 4096), 8<<20)
	for sc.Scan() {
		var req toolRequest
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil || req.Type != "tool_request" {
			continue
		}
		raw, err := h.response(req)
		if err != nil {
			return
		}
		if _, err := c.Write(append(raw, '\n')); err != nil {
			return
		}
	}
}

func (h *Host) response(req toolRequest) ([]byte, error) {
	var resp toolResponse
	resp.Type = "tool_response"
	resp.Data.RequestID = req.Data.RequestID
	resp.Data.Error = "application closed"
	var raw []byte
	var err error
	t, _ := toolNamed(req.Data.Name)
	h.env.Serve(t.offUI, func() {
		resp.Data.Result, err = h.callFrom(req.Data.ClientID, req.Data.Name, req.Data.Payload)
		resp.Data.Error = ""
		if err != nil {
			resp.Data.Error = err.Error()
		}
		// Results may contain live document maps; serialize before leaving their owner.
		raw, err = json.Marshal(resp)
	})
	if raw == nil && err == nil {
		raw, err = json.Marshal(resp)
	}
	if err != nil {
		return nil, fmt.Errorf("encode tool response: %w", err)
	}
	return raw, nil
}
