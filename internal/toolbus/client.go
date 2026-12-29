package toolbus

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync/atomic"
)

// maxReply bounds a reply frame; an image result is the largest.
const maxReply = 64 << 20

var requestID atomic.Int64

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
// for and codeRoot the checkout that holds its code, "" when unknown. A failed call returns the tool's error message,
// except: *DialError when nothing was listening, ErrRetry when the owner did
// not run the call, and *NoReplyError when it was sent and not answered.
func Call(ctx context.Context, sock, clientID, projectRoot, codeRoot, name string, args json.RawMessage) (json.RawMessage, error) {
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	req := toolRequest{ClientID: clientID, ProjectRoot: projectRoot, CodeRoot: codeRoot, RequestID: int(requestID.Add(1)), Name: name, Payload: args}
	resp, err := roundTrip[toolRequest, toolResponse](ctx, sock, frame[toolRequest]{Type: "tool_request", Data: req}, "tool_response")
	switch {
	case err != nil:
		return nil, err
	case resp.Retry:
		return nil, ErrRetry
	case resp.Error != "":
		return nil, errors.New(resp.Error)
	}
	return resp.Result, nil
}

// roundTrip sends req on a new connection to sock and returns the data of the
// reply, which must be a frame of type replyType.
func roundTrip[Req, Resp any](ctx context.Context, sock string, req frame[Req], replyType string) (Resp, error) {
	var none Resp
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "unix", sock)
	if err != nil {
		return none, &DialError{Err: err}
	}
	defer func() { _ = conn.Close() }()
	defer context.AfterFunc(ctx, func() { _ = conn.Close() })()

	raw, err := json.Marshal(req)
	if err != nil {
		return none, fmt.Errorf("encode %s: %w", req.Type, err)
	}
	if _, err := conn.Write(append(raw, '\n')); err != nil {
		return none, &NoReplyError{Err: fmt.Errorf("send to Blueline: %w", err)}
	}
	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 64<<10), maxReply)
	if !sc.Scan() {
		if err := sc.Err(); err != nil {
			return none, &NoReplyError{Err: fmt.Errorf("read from Blueline: %w", err)}
		}
		return none, &NoReplyError{Err: errors.New("the connection to Blueline closed without a reply")}
	}
	var resp frame[Resp]
	if err := json.Unmarshal(sc.Bytes(), &resp); err != nil {
		return none, &NoReplyError{Err: fmt.Errorf("invalid reply from Blueline: %w", err)}
	}
	if resp.Type != replyType {
		return none, &NoReplyError{Err: fmt.Errorf("Blueline answered %s with %q", req.Type, resp.Type)} //nolint:staticcheck // Blueline is a name
	}
	return resp.Data, nil
}
