package agentchat

import (
	"blueline/internal/agent"
	"context"
	"errors"
	"slices"
	"strings"
	"time"
)

// Turn is the running turn's activity: what the agent has said and done so
// far, its usage, and the permission questions it waits on.
type Turn struct {
	Started  time.Time
	Activity time.Time // when the provider last reported activity
	Steps    []Step
	Usage    agent.Usage
	Pending  []*Question // questions the turn waits on, in the order asked
	// Revision counts the changes of the turn's steps and questions. Text that
	// only continues the last step is not one: it may arrive many times a second.
	Revision int
}

// NewTurn is a turn started at the given time, which counts as its latest
// activity until the provider reports any.
func NewTurn(at time.Time) Turn { return Turn{Started: at, Activity: at} }

// touch marks step i as changed.
func (t *Turn) touch(i int) {
	t.Revision++
	t.Steps[i].Revision = t.Revision
}

func (t *Turn) add(step Step) {
	t.Steps = append(t.Steps, step)
	t.touch(len(t.Steps) - 1)
}

// Apply adds provider activity reported at the given time to the turn: text
// continues the last message or thought, and a call updates the step with the
// same ID. Any other activity ends the thought in progress.
func (t *Turn) Apply(event agent.Event, at time.Time) {
	if event.Usage != nil {
		t.Usage = t.Usage.Merge(*event.Usage)
	}
	if event.Text == "" && !event.NewMessage && event.Call == nil && event.Plan == nil && event.Notice == nil {
		return
	}
	last := len(t.Steps) - 1
	continues := event.Text != "" && event.Call == nil && !event.NewMessage && last >= 0 && t.Steps[last].Call == nil && !t.Steps[last].Meta() && t.Steps[last].Thought == event.Thought
	if !continues {
		t.EndThought(at)
	}
	since := t.Activity
	t.Activity = at
	if event.Plan != nil {
		t.setPlan(event.Plan)
	}
	if event.Notice != nil {
		t.add(Step{Notice: event.Notice})
	}
	if call := event.Call; call != nil {
		if i := slices.IndexFunc(t.Steps, func(s Step) bool { return s.Call != nil && s.Call.ID == call.ID }); i >= 0 {
			step := &t.Steps[i]
			running := step.Call.Status == agent.ToolRunning
			step.Call = step.Call.Merge(*call)
			if running && step.Call.Status != agent.ToolRunning {
				step.Took = at.Sub(step.Started)
			}
			t.touch(i)
			return
		}
		t.add(Step{Call: call, Started: at})
		return
	}
	if continues {
		if t.Steps[last].Text == "" {
			t.touch(last) // a message shows from its first text on
		}
		t.Steps[last].Text += event.Text
		return
	}
	if event.Text == "" && !event.NewMessage {
		return
	}
	t.add(Step{Text: event.Text, Thought: event.Thought, Thinking: event.Thought, Started: since})
}

// setPlan keeps the turn's single plan step: the first plan appends it, later
// ones replace its entries in place, and an empty one removes it.
func (t *Turn) setPlan(plan []agent.PlanEntry) {
	i := slices.IndexFunc(t.Steps, func(s Step) bool { return s.Plan != nil })
	switch {
	case len(plan) == 0 && i >= 0:
		t.Steps = slices.Delete(t.Steps, i, i+1)
		t.Revision++
	case len(plan) == 0:
	case i >= 0:
		t.Steps[i].Plan = plan
		t.touch(i)
	default:
		t.add(Step{Plan: plan})
	}
}

// CallStep is the index of the step for the call id, or -1.
func (t *Turn) CallStep(id string) int {
	if id == "" {
		return -1
	}
	return slices.IndexFunc(t.Steps, func(s Step) bool { return s.Call != nil && s.Call.ID == id })
}

// Calls is the turn's calls in the order they started.
func (t *Turn) Calls() []agent.Call {
	var calls []agent.Call
	for _, step := range t.Steps {
		if step.Call != nil {
			calls = append(calls, *step.Call)
		}
	}
	return calls
}

// EndThought times the thought in progress, if any, as ending at.
func (t *Turn) EndThought(at time.Time) {
	if last := len(t.Steps) - 1; last >= 0 && t.Steps[last].Thinking {
		step := &t.Steps[last]
		step.Thinking, step.Took = false, at.Sub(step.Started)
		t.touch(last)
	}
}

// endCalls times the calls still running when the turn ends at. None is
// waiting for an answer any more.
func (t *Turn) endCalls(at time.Time) {
	for i := range t.Steps {
		step := &t.Steps[i]
		step.Asking = false
		if step.Call != nil && step.Call.Status == agent.ToolRunning {
			step.Took = at.Sub(step.Started)
		}
	}
}

// Finish ends the turn at the given time and returns the agent's reply: its
// closing message, with the steps before it. summary is the provider's own
// account of the turn, and err why it stopped early; a cancelled turn was
// stopped by the person.
func (t *Turn) Finish(at time.Time, summary string, err error) Message {
	t.EndThought(at)
	t.endCalls(at)
	reply := Message{Role: RoleAgent, Took: at.Sub(t.Started), Usage: t.Usage, At: at}
	switch {
	case errors.Is(err, context.Canceled):
		reply.Ended, summary = Stopped, ""
	case err != nil:
		reply.Error = err.Error()
		if diagnostic := (*agent.DiagnosticError)(nil); errors.As(err, &diagnostic) {
			reply.Error = diagnostic.Shown()
		}
		reply.Ended, summary = Failed, ""
	}
	reply.Text, reply.Steps = closingMessage(t.Steps, summary)
	if reply.Text == "" && reply.Ended == "" {
		reply.Text = "Done."
	}
	return reply
}

// closingMessage splits a finished turn into its closing message and the
// steps before it. With no streamed text it is the provider's summary.
func closingMessage(steps []Step, summary string) (string, []Step) {
	// Plan, notice and permission steps may trail the closing message.
	last := len(steps) - 1
	for last >= 0 && steps[last].Meta() {
		last--
	}
	if last >= 0 && steps[last].Said() {
		return strings.TrimSpace(steps[last].Text), slices.Delete(slices.Clone(steps), last, last+1)
	}
	if slices.ContainsFunc(steps, Step.Said) {
		// The turn spoke but ended on a tool call; the summary would repeat it.
		return "", steps
	}
	return summary, steps
}
