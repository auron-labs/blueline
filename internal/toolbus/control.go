package toolbus

import (
	"blueline/internal/buildinfo"
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"
)

// The kinds of owner of the shared tool socket.
const (
	OwnerApp    = "app"
	OwnerDaemon = "daemon"
)

// statusTimeout bounds a status request. A peer from before control frames
// ignores them without replying.
const statusTimeout = time.Second

// Control answers the owner's control frames. Release complies with a release
// request: it saves, gives up ownership and returns once that is done, and
// the reply goes out after it returns. A nil Release refuses. Replied, when
// set, is called once that reply has been written or has failed, so the owner
// can exit without dropping it.
type Control struct {
	Owner   string
	URL     string // where the owner serves the web UI, if it does
	Release func() error
	Replied func()

	// status is taken when the owner claims the socket: describing the
	// executable at each request would describe a binary rebuilt since, and
	// hide that the owner runs an older build.
	status Status
}

// Status describes the owner of the tool socket: who it is and which
// executable it runs, so a client can tell whether the build changed.
type Status struct {
	Owner      string    `json:"owner"`
	PID        int       `json:"pid"`
	Build      string    `json:"build"`
	Executable string    `json:"executable,omitempty"`
	Size       int64     `json:"size,omitempty"`
	ModTime    time.Time `json:"mod_time,omitzero"`
	URL        string    `json:"url,omitempty"`
}

type controlRequest struct {
	Type string `json:"type"`
	Data struct {
		RequestID int    `json:"request_id"`
		Op        string `json:"op"`
	} `json:"data"`
}

type controlResponse struct {
	Type string `json:"type"`
	Data struct {
		RequestID int     `json:"request_id"`
		Status    *Status `json:"status,omitempty"`
		Error     string  `json:"error,omitempty"`
	} `json:"data"`
}

// SelfStatus describes this process as an owner of the given kind. The
// executable fields stay empty when it cannot be inspected.
func SelfStatus(owner string) Status {
	st := Status{Owner: owner, PID: os.Getpid(), Build: buildinfo.String()}
	exe, err := os.Executable()
	if err != nil {
		return st
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	info, err := os.Stat(exe)
	if err != nil {
		return st
	}
	st.Executable, st.Size, st.ModTime = exe, info.Size(), info.ModTime()
	return st
}

// answerControl returns the reply, and the function to call once it has been
// written, nil when there is none.
func answerControl(ctl *Control, frame []byte) (*controlResponse, func()) {
	var req controlRequest
	if err := json.Unmarshal(frame, &req); err != nil {
		return nil, nil
	}
	var after func()
	var resp controlResponse
	resp.Type = "control_response"
	resp.Data.RequestID = req.Data.RequestID
	switch req.Data.Op {
	case "status":
		st := ctl.status
		resp.Data.Status = &st
	case "release":
		if ctl.Release == nil {
			resp.Data.Error = "the Blueline " + ctl.Owner + " keeps the tool host"
		} else {
			if err := ctl.Release(); err != nil {
				resp.Data.Error = err.Error()
			}
			after = ctl.Replied
		}
	default:
		resp.Data.Error = "unknown control request " + req.Data.Op
	}
	return &resp, after
}

// QueryStatus asks the owner of the socket at sock who it is.
func QueryStatus(ctx context.Context, sock string) (Status, error) {
	ctx, cancel := context.WithTimeout(ctx, statusTimeout)
	defer cancel()
	resp, err := control(ctx, sock, "status")
	if err != nil {
		return Status{}, err
	}
	if resp.Data.Error != "" {
		return Status{}, errors.New(resp.Data.Error)
	}
	if resp.Data.Status == nil {
		return Status{}, &NoReplyError{Err: errors.New("status reply without a status")}
	}
	return *resp.Data.Status, nil
}

// Release asks the owner of the socket at sock to save, give up ownership and
// exit, and waits for its answer until ctx ends. The owner answers once it has
// saved, so send it only to an owner that answered QueryStatus. A daemon still
// saving when ctx ends may have complied regardless.
func Release(ctx context.Context, sock string) error {
	resp, err := control(ctx, sock, "release")
	if err != nil {
		return err
	}
	if resp.Data.Error != "" {
		return errors.New(resp.Data.Error)
	}
	return nil
}

func control(ctx context.Context, sock, op string) (*controlResponse, error) {
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "unix", sock)
	if err != nil {
		return nil, &DialError{Err: err}
	}
	defer func() { _ = conn.Close() }()
	defer context.AfterFunc(ctx, func() { _ = conn.Close() })()

	var req controlRequest
	req.Type = "control_request"
	req.Data.RequestID = int(requestID.Add(1))
	req.Data.Op = op
	raw, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("encode control request: %w", err)
	}
	if _, err := conn.Write(append(raw, '\n')); err != nil {
		return nil, &NoReplyError{Err: err}
	}
	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 4096), 1<<20)
	if !sc.Scan() {
		err := sc.Err()
		if err == nil {
			err = errors.New("the connection closed without a reply")
		}
		return nil, &NoReplyError{Err: err}
	}
	var resp controlResponse
	if err := json.Unmarshal(sc.Bytes(), &resp); err != nil || resp.Type != "control_response" {
		return nil, &NoReplyError{Err: fmt.Errorf("invalid reply to %s: %q", op, sc.Text())}
	}
	return &resp, nil
}
