package toolbus

import (
	"blueline/internal/buildinfo"
	"context"
	"encoding/json"
	"errors"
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
}

// owner answers control frames on a claimed socket. Its status is taken at
// the claim: describing the executable at each request would describe a
// binary rebuilt since, and hide that the owner runs an older build.
type owner struct {
	Control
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
	RequestID int    `json:"request_id"`
	Op        string `json:"op"`
}

type controlResponse struct {
	RequestID int     `json:"request_id"`
	Status    *Status `json:"status,omitempty"`
	Error     string  `json:"error,omitempty"`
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

// SameBuild reports whether s and o run the same executable. The build
// string alone does not tell two builds of an edited tree apart.
func (s Status) SameBuild(o Status) bool {
	return s.Build == o.Build && s.Executable == o.Executable && s.Size == o.Size && s.ModTime.Equal(o.ModTime)
}

// answer returns the reply to a control frame, and the function to call once
// it has been written, nil when there is none.
func (own *owner) answer(raw []byte) (frame[controlResponse], func()) {
	resp := frame[controlResponse]{Type: "control_response"}
	var req frame[controlRequest]
	if err := json.Unmarshal(raw, &req); err != nil {
		resp.Data.Error = "invalid control request: " + err.Error()
		return resp, nil
	}
	resp.Data.RequestID = req.Data.RequestID
	var after func()
	switch req.Data.Op {
	case "status":
		st := own.status
		resp.Data.Status = &st
	case "release":
		if own.Release == nil {
			resp.Data.Error = "the Blueline " + own.Owner + " keeps the tool host"
		} else {
			if err := own.Release(); err != nil {
				resp.Data.Error = err.Error()
			}
			after = own.Replied
		}
	default:
		resp.Data.Error = "unknown control request " + req.Data.Op
	}
	return resp, after
}

// QueryStatus asks the owner of the socket at sock who it is.
func QueryStatus(ctx context.Context, sock string) (Status, error) {
	ctx, cancel := context.WithTimeout(ctx, statusTimeout)
	defer cancel()
	resp, err := control(ctx, sock, "status")
	if err != nil {
		return Status{}, err
	}
	if resp.Error != "" {
		return Status{}, errors.New(resp.Error)
	}
	if resp.Status == nil {
		return Status{}, &NoReplyError{Err: errors.New("status reply without a status")}
	}
	return *resp.Status, nil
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
	if resp.Error != "" {
		return errors.New(resp.Error)
	}
	return nil
}

func control(ctx context.Context, sock, op string) (controlResponse, error) {
	req := frame[controlRequest]{Type: "control_request", Data: controlRequest{RequestID: int(requestID.Add(1)), Op: op}}
	return roundTrip[controlRequest, controlResponse](ctx, sock, req, "control_response")
}
