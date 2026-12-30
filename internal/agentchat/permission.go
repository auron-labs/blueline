package agentchat

import (
	"blueline/internal/agent"
	"slices"
	"time"
)

// Allowance is the kinds of action the person allowed for one turn. Each turn
// takes its own, so what the person allows ends with the turn. Only the
// goroutine that owns the Turn uses it.
type Allowance map[actionKind]bool

// actionKind is a kind of action as the person was shown it.
type actionKind struct{ kind, title string }

func (a Allowance) allow(request agent.Permission) {
	if request.ForTurn {
		a[actionKind{request.Kind, request.Title}] = true
	}
}

// Covers reports whether the person already allowed the request for the turn.
func (a Allowance) Covers(request agent.Permission) bool {
	return request.ForTurn && a[actionKind{request.Kind, request.Title}]
}

// Question is a permission request waiting for the person.
type Question struct {
	Request agent.Permission
	allowed Allowance // of the turn that asks
	asked   time.Time
	reply   chan agent.Decision // buffered; answered once
}

// NewQuestion is the request asked at the given time by the turn with allowed.
func NewQuestion(request agent.Permission, allowed Allowance, at time.Time) *Question {
	return &Question{Request: request, allowed: allowed, asked: at, reply: make(chan agent.Decision, 1)}
}

// Decide answers the question without the person, for one the turn no longer
// shows or has already allowed.
func (q *Question) Decide(decision agent.Decision) { q.reply <- decision }

// Reply receives the one answer, from Answer or Decide.
func (q *Question) Reply() <-chan agent.Decision { return q.reply }

// Ask queues the question. The call it is about has not run yet, so the
// question stands in its place.
func (t *Turn) Ask(q *Question) {
	t.Pending = append(t.Pending, q)
	t.setAsking(q.Request, true)
}

// setAsking marks the call the request is about, and the sub-agent that makes
// it as changed.
func (t *Turn) setAsking(request agent.Permission, asking bool) {
	t.Revision++
	if i := t.CallStep(request.CallID); i >= 0 {
		t.Steps[i].Asking = asking
		t.touch(i)
	}
	if i := t.CallStep(request.Parent); i >= 0 {
		t.touch(i)
	}
}

// Drop takes the question off the queue, reporting whether it was waiting.
func (t *Turn) Drop(q *Question) bool {
	i := slices.Index(t.Pending, q)
	if i < 0 {
		return false
	}
	t.Pending = slices.Delete(t.Pending, i, i+1)
	t.setAsking(q.Request, false)
	return true
}

// Answer resolves a question once, at the given time; a stale answer does
// nothing. An allow for the turn also lets through the questions of that kind
// already waiting.
func (t *Turn) Answer(q *Question, decision agent.Decision, at time.Time) {
	if !t.Drop(q) {
		return
	}
	t.recordAnswer(q, decision, at)
	q.reply <- decision
	if decision != agent.AllowTurn {
		return
	}
	q.allowed.allow(q.Request)
	for _, waiting := range slices.Clone(t.Pending) {
		if waiting.allowed.Covers(waiting.Request) {
			t.Drop(waiting)
			waiting.reply <- agent.AllowOnce
		}
	}
}

// recordAnswer leaves the answer in the turn's transcript, ahead of the call it
// lets run when that is one of the agent's own.
func (t *Turn) recordAnswer(q *Question, decision agent.Decision, at time.Time) {
	request := q.Request
	step := Step{Permission: &PermissionTrace{Title: request.Title, Detail: request.Detail, Parent: request.Parent, Decision: decision, Took: at.Sub(q.asked)}}
	if i := t.CallStep(request.CallID); i >= 0 && t.Steps[i].Call.Parent == "" && !t.Steps[i].Call.Subagent {
		t.Steps = slices.Insert(t.Steps, i, step)
		t.touch(i)
		return
	}
	t.add(step)
}
