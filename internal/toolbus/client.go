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

// DialError means nothing accepted the connection, so the call was not sent.
type DialError struct{ Err error }

func (e *DialError) Error() string {
	return fmt.Sprintf("Blueline is not running. Open Blueline with this project, then retry. (%v)", e.Err)
}

func (e *DialError) Unwrap() error { return e.Err }

// NoReplyError means the request was sent but no valid reply came back. The
// call may have run, so callers must not send it again.
type NoReplyError struct{ Err error }

func (e *NoReplyError) Error() string { return e.Err.Error() }

func (e *NoReplyError) Unwrap() error { return e.Err }

// Call sends one tool call for clientID to the socket at sock and returns the
// tool's result as JSON. projectRoot is the project the client was started
// for, "" when unknown. A failed call returns the tool's error message,
// except: *DialError when nothing was listening, ErrRetry when the owner did
// not run the call, and *NoReplyError when it was sent and not answered.
func Call(ctx context.Context, sock, clientID, projectRoot, name string, args json.RawMessage) (json.RawMessage, error) {
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "unix", sock)
	if err != nil {
		return nil, &DialError{Err: err}
	}
	defer func() { _ = conn.Close() }()
	defer context.AfterFunc(ctx, func() { _ = conn.Close() })()

	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	var req request
	req.Type = "tool_request"
	req.Data.ClientID = clientID
	req.Data.ProjectRoot = projectRoot
	req.Data.RequestID = int(requestID.Add(1))
	req.Data.Name = name
	req.Data.Payload = args
	raw, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("encode tool request: %w", err)
	}
	if _, err := conn.Write(append(raw, '\n')); err != nil {
		return nil, &NoReplyError{Err: fmt.Errorf("send to Blueline: %w", err)}
	}

	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 64<<10), 64<<20)
	if !sc.Scan() {
		if err := sc.Err(); err != nil {
			return nil, &NoReplyError{Err: fmt.Errorf("read from Blueline: %w", err)}
		}
		return nil, &NoReplyError{Err: errors.New("the connection to Blueline closed without a reply")}
	}
	var resp response
	if err := json.Unmarshal(sc.Bytes(), &resp); err != nil {
		return nil, &NoReplyError{Err: fmt.Errorf("invalid reply from Blueline: %w", err)}
	}
	if resp.Data.Retry {
		return nil, ErrRetry
	}
	if resp.Data.Error != "" {
		return nil, errors.New(resp.Data.Error)
	}
	return resp.Data.Result, nil
}
