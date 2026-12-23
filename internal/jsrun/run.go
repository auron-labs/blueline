// Package jsrun is the sandbox Blueline runs JavaScript and TypeScript in:
// a moejs runtime with a time and memory limit and no dynamic code, an
// optional console and seeded Math.random, a module loader confined to one
// folder, and the wording of what went wrong at which line.
package jsrun

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/MoeForge/moejs"
)

// memoryLimit is the heap a run's JavaScript may hold.
const memoryLimit = 64 << 20

// errMemoryLimit is what a run that outgrew memoryLimit fails with.
var errMemoryLimit = errors.New("script memory limit exceeded")

const (
	maxConsoleLines     = 50
	maxConsoleLineBytes = 500
)

// Options are what a run offers its code beyond the language.
type Options struct {
	// Seed, when set, makes Math.random a generator seeded from it, so a run
	// draws the same numbers every time.
	Seed string
	// Console, when set, receives what console.log, warn and error write: one
	// line each, the first 50 lines, each cut at 500 bytes.
	Console *[]string
}

// Run is one runtime with its limits. Its context bounds compiling for the
// run too, and expires with the time limit.
type Run struct {
	*moejs.Runtime
	Ctx    context.Context //nolint:containedctx // a run and its deadline end together
	cancel context.CancelFunc
	stop   func() bool
}

// New starts a run that stops with cause once limit has passed. Close it.
func New(limit time.Duration, cause error, opts Options) (*Run, error) {
	ctx, cancel := context.WithTimeoutCause(context.Background(), limit, cause)
	rt := moejs.NewRuntime(moejs.Options{MutableIntrinsics: opts.Seed != "", DisableDynamicCode: true, MemoryLimit: memoryLimit})
	// The runtime is dropped with the run, so a late interrupt harms nothing.
	r := &Run{Runtime: rt, Ctx: ctx, cancel: cancel, stop: context.AfterFunc(ctx, func() { rt.Interrupt(context.Cause(ctx)) })}
	if opts.Console != nil {
		if err := r.installConsole(opts.Console); err != nil {
			r.Close()
			return nil, err
		}
	}
	if opts.Seed != "" {
		if err := r.seedRandom(opts.Seed); err != nil {
			r.Close()
			return nil, err
		}
	}
	return r, nil
}

// Close ends the run's time limit.
func (r *Run) Close() {
	r.stop()
	r.cancel()
}

// Stopped is the limit that ended err: the cause New was given when the time
// ran out, errMemoryLimit, or nil when no limit did.
func (r *Run) Stopped(err error) error {
	if cause := context.Cause(r.Ctx); cause != nil && (errors.Is(err, cause) || errors.Is(err, context.DeadlineExceeded)) {
		return cause //nolint:wrapcheck // the cause New was given, returned as it is
	}
	if errors.Is(err, moejs.ErrMemoryLimit) {
		return errMemoryLimit
	}
	return nil
}

func (r *Run) installConsole(lines *[]string) error {
	console := map[string]any{}
	for _, level := range []string{"log", "warn", "error"} {
		console[level] = moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if len(*lines) >= maxConsoleLines {
				return moejs.Undefined(), nil
			}
			parts := make([]string, len(args))
			for i, a := range args {
				if v, err := r.ToGo(a); err == nil {
					if s, ok := v.(string); ok {
						parts[i] = s
						continue
					}
				}
				b, err := r.AppendJSON(nil, a)
				if err != nil {
					b = []byte("[unprintable]")
				}
				parts[i] = string(b)
			}
			line := strings.Join(parts, " ")
			if level != "log" {
				line = level + ": " + line
			}
			if len(line) > maxConsoleLineBytes {
				line = strings.ToValidUTF8(line[:maxConsoleLineBytes], "") + "…"
			}
			*lines = append(*lines, line)
			return moejs.Undefined(), nil
		})
	}
	if err := r.SetGlobal("console", console); err != nil {
		return fmt.Errorf("set global console: %w", err)
	}
	return nil
}

var randomPrelude = sync.OnceValues(func() (*moejs.Script, error) {
	return moejs.CompileScript("prelude", `Math.random = globalThis.__random; delete globalThis.__random;`)
})

// seedRandom replaces Math.random with an xorshift generator seeded by FNV-1
// over the seed's runes. Scripts draw layouts from it, so changing either
// changes what existing designs show.
func (r *Run) seedRandom(seed string) error {
	state := uint32(2166136261)
	for _, c := range seed {
		state = state*16777619 ^ uint32(c) //nolint:gosec // G115: c is a rune from range, always non-negative
	}
	if state == 0 {
		state = 1
	}
	random := moejs.NativeFunc(func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		state ^= state << 13
		state ^= state >> 17
		state ^= state << 5
		return moejs.Number(float64(state) / 4294967296.0), nil
	})
	if err := r.SetGlobal("__random", random); err != nil {
		return fmt.Errorf("set global __random: %w", err)
	}
	prelude, err := randomPrelude()
	if err != nil {
		return fmt.Errorf("compile random prelude: %w", err)
	}
	if _, err := r.RunScript(prelude); err != nil {
		return fmt.Errorf("run random prelude: %w", err)
	}
	return nil
}

// Message words a thrown value in one line: the Go error a host function
// returned, else "Name: message" for an Error (the name alone when the message
// is empty), else the thrown value itself.
func Message(exc *moejs.Exception) string {
	if cause := exc.Unwrap(); cause != nil {
		return cause.Error()
	}
	msg := exc.Error()
	if exc.Name() != "" {
		msg = exc.Name()
		if exc.Message() != "" {
			msg += ": " + exc.Message()
		}
	}
	msg, _, _ = strings.Cut(msg, "\n")
	return msg
}

// Frame is a position in compiled code: the name it was compiled with, and a
// line and column from one.
type Frame struct {
	Name         string
	Line, Column int
}

var stackFrame = regexp.MustCompile(`\(?([^\s()]+):(\d+):(\d+)\)?$`)

// Where is the innermost frame of the exception's stack in code compiled
// under a name ours accepts. Frames of host functions and of other code
// have no line to fix.
func (r *Run) Where(exc *moejs.Exception, ours func(name string) bool) (Frame, bool) {
	trace := r.StackTrace(exc)
	if trace == "" {
		trace = exc.Stack // a thrown value that is not an Error
	}
	for line := range strings.SplitSeq(trace, "\n") {
		m := stackFrame.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil || !ours(m[1]) {
			continue
		}
		row, _ := strconv.Atoi(m[2])
		col, _ := strconv.Atoi(m[3])
		return Frame{m[1], row, col}, true
	}
	return Frame{}, false
}
