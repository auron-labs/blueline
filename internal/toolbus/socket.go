// Package toolbus carries tool calls over a unix socket as newline-delimited
// frames: a tool_request from a client, answered by a tool_response.
package toolbus

import (
	"bufio"
	"encoding/json"
	"fmt"
	"maquette/internal/errreport"
	"maquette/internal/toolhost"
	"net"
	"os"
	"path/filepath"
)

// request and response are the wire frames:
// {"type":"tool_request","data":{"client_id","request_id","name","payload"}}.
type request struct {
	Type string `json:"type"`
	Data struct {
		ClientID  string          `json:"client_id"`
		RequestID int             `json:"request_id"`
		Name      string          `json:"name"`
		Payload   json.RawMessage `json:"payload"`
	} `json:"data"`
}

type response struct {
	Type string `json:"type"`
	Data struct {
		RequestID int             `json:"request_id"`
		Result    json.RawMessage `json:"result,omitempty"`
		Error     string          `json:"error,omitempty"`
	} `json:"data"`
}

// AppSocketPath is the running app's tool socket, ~/.maquette/socket/maquette.sock.
func AppSocketPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".maquette", "socket", "maquette.sock")
}

// ServeSocket listens on the tool bus socket and answers
// tool_request frames until the app exits.
func ServeSocket(h *toolhost.Host, sockPath string) (net.Listener, error) {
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
			go handleConn(h, c)
		}
	}()
	return ln, nil
}

func handleConn(h *toolhost.Host, c net.Conn) {
	defer func() { _ = c.Close() }()
	defer errreport.Recover()
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 4096), 8<<20)
	for sc.Scan() {
		var req request
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil || req.Type != "tool_request" {
			continue
		}
		var resp response
		resp.Type = "tool_response"
		resp.Data.RequestID = req.Data.RequestID
		var err error
		resp.Data.Result, err = h.Serve(req.Data.ClientID, req.Data.Name, req.Data.Payload)
		if err != nil {
			resp.Data.Error = err.Error()
		}
		raw, err := json.Marshal(resp)
		if err != nil {
			errreport.Capture(fmt.Errorf("encode tool response: %w", err))
			return
		}
		if _, err := c.Write(append(raw, '\n')); err != nil {
			return
		}
	}
}
