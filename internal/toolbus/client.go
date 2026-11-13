package toolbus

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync/atomic"
	"time"
)

const dialTimeout = time.Second

var requestID atomic.Int64

// Reachable reports whether something accepts connections on the socket at
// sock.
func Reachable(sock string) bool {
	dialer := net.Dialer{Timeout: dialTimeout}
	conn, err := dialer.DialContext(context.Background(), "unix", sock)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// Call sends one tool call for clientID to the socket at sock and returns the
// tool's result as JSON. A failed call returns the tool's error message.
func Call(ctx context.Context, sock, clientID, name string, args json.RawMessage) (json.RawMessage, error) {
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "unix", sock)
	if err != nil {
		return nil, fmt.Errorf("Maquette is not running. Open Maquette with this project, then retry. (%w)", err) //nolint:staticcheck // ST1005: the message is shown to the user as written
	}
	defer func() { _ = conn.Close() }()
	defer context.AfterFunc(ctx, func() { _ = conn.Close() })()

	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	var req request
	req.Type = "tool_request"
	req.Data.ClientID = clientID
	req.Data.RequestID = int(requestID.Add(1))
	req.Data.Name = name
	req.Data.Payload = args
	raw, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("encode tool request: %w", err)
	}
	if _, err := conn.Write(append(raw, '\n')); err != nil {
		return nil, fmt.Errorf("send to Maquette: %w", err)
	}

	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 64<<10), 64<<20)
	if !sc.Scan() {
		if err := sc.Err(); err != nil {
			return nil, fmt.Errorf("read from Maquette: %w", err)
		}
		return nil, errors.New("the connection to Maquette closed without a reply")
	}
	var resp response
	if err := json.Unmarshal(sc.Bytes(), &resp); err != nil {
		return nil, fmt.Errorf("invalid reply from Maquette: %w", err)
	}
	if resp.Data.Error != "" {
		return nil, errors.New(resp.Data.Error)
	}
	return resp.Data.Result, nil
}
