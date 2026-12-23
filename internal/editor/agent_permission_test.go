package editor

import (
	"blueline/internal/agent"
	"blueline/internal/agentchat"
	"blueline/internal/ble"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/auron-labs/mygo/ui"
)

// permissionPanel is a panel mid-turn whose "UI thread" is the test: updates
// the turn's goroutines post run only when the test pumps them.
type permissionPanel struct {
	a       *editorApp
	tt      *ui.Tester
	updates chan func()
}

func newPermissionPanel(t *testing.T) *permissionPanel {
	t.Helper()
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	a.agent.running, a.agent.turnID = true, "turn-1"
	tt := newTester(func() { a.agentView() }, 300, 720)
	return &permissionPanel{a: a, tt: tt, updates: make(chan func(), 8)}
}

func (p *permissionPanel) update(fn func()) { p.updates <- fn }

func (p *permissionPanel) pump(t *testing.T) {
	t.Helper()
	select {
	case fn := <-p.updates:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("no update was posted")
	}
	settle(p.tt)
}

type permissionAnswer struct {
	decision agent.Decision
	err      error
}

func (p *permissionPanel) ask(ctx context.Context, request agent.Permission) <-chan permissionAnswer {
	return p.askThrough(ctx, p.a.turnPermit(p.update, "turn-1"), request)
}

// askThrough asks as the turn that permit belongs to does.
func (p *permissionPanel) askThrough(ctx context.Context, permit agent.Permit, request agent.Permission) <-chan permissionAnswer {
	answered := make(chan permissionAnswer, 1)
	go func() {
		decision, err := permit(ctx, request)
		answered <- permissionAnswer{decision, err}
	}()
	return answered
}

func TestAgentPanelAsksBeforeActing(t *testing.T) {
	request := agent.Permission{Title: "Run rm -rf build", Kind: "execute", Detail: "rm -rf build", ForTurn: true}
	for _, tc := range []struct {
		click string
		want  agent.Decision
	}{
		{"Allow: Run rm -rf build", agent.AllowOnce},
		{"Deny: Run rm -rf build", agent.Deny},
		{"Allow for this turn: Run rm -rf build", agent.AllowTurn},
	} {
		t.Run(tc.click, func(t *testing.T) {
			p := newPermissionPanel(t)
			answered := p.ask(context.Background(), request)
			p.pump(t)
			if !p.tt.HasText("Run rm -rf build") || !p.tt.HasText("rm -rf build") {
				t.Fatalf("the card does not show the action: %v", p.tt.Texts())
			}
			select {
			case <-answered:
				t.Fatal("the turn did not wait for the answer")
			default:
			}
			if err := p.tt.Click(tc.click); err != nil {
				t.Fatal(err)
			}
			if got := <-answered; got.decision != tc.want || got.err != nil {
				t.Fatalf("answer=%+v, want %v", got, tc.want)
			}
			settle(p.tt)
			if p.tt.HasText("Needs you") || len(p.a.agent.turn.Pending) != 0 {
				t.Fatal("the card stayed after the answer")
			}
		})
	}
}

// answerAsked waits for the question the latest ask posted and clicks label.
func (p *permissionPanel) answerAsked(t *testing.T, answered <-chan permissionAnswer, label string) agent.Decision {
	t.Helper()
	p.pump(t)
	if err := p.tt.Click(label); err != nil {
		t.Fatalf("%s: %v", label, err)
	}
	got := <-answered
	settle(p.tt)
	return got.decision
}

// passed reports what a request the person is not asked about was answered.
func (p *permissionPanel) passed(t *testing.T, answered <-chan permissionAnswer) agent.Decision {
	t.Helper()
	p.pump(t)
	if len(p.a.agent.turn.Pending) != 0 {
		t.Fatalf("asked about %+v", p.a.agent.turn.Pending[0].Request)
	}
	return (<-answered).decision
}

func TestAllowForTheTurnCoversOnlyThatKindInThatTurn(t *testing.T) {
	p := newPermissionPanel(t)
	ctx := context.Background()
	turn := p.a.turnPermit(p.update, "turn-1")
	command := agent.Permission{Title: "Run a command", Kind: "execute", Detail: "go test", ForTurn: true}
	if got := p.answerAsked(t, p.askThrough(ctx, turn, command), "Allow for this turn: Run a command"); got != agent.AllowTurn {
		t.Fatalf("answer=%v", got)
	}

	command.Detail = "go vet"
	if got := p.passed(t, p.askThrough(ctx, turn, command)); got != agent.AllowOnce {
		t.Fatalf("a later command got %v", got)
	}

	for _, other := range []agent.Permission{
		{Title: "Edit a file", Kind: "edit", Detail: "a.go", ForTurn: true},
		{Title: "Delete a file", Kind: "delete", Detail: "a.go", ForTurn: true},
		{Title: "go test", Kind: "execute", Detail: "go test"}, // not a known kind of action
	} {
		if got := p.answerAsked(t, p.askThrough(ctx, turn, other), "Deny: "+other.Title); got != agent.Deny {
			t.Fatalf("%s: answer=%v", other.Title, got)
		}
	}

	// The conversation's next turn has the same token and asks again.
	next := p.a.turnPermit(p.update, "turn-1")
	if got := p.answerAsked(t, p.askThrough(ctx, next, command), "Deny: Run a command"); got != agent.Deny {
		t.Fatalf("the allow outlived its turn: %v", got)
	}
}

func TestAllowingFileDeletionDoesNotAllowDesignDeletion(t *testing.T) {
	p := newPermissionPanel(t)
	turn := p.a.turnPermit(p.update, "turn-1")
	file := agent.Permission{Title: "Delete a file", Kind: "delete", Detail: "a.go", ForTurn: true}
	p.answerAsked(t, p.askThrough(context.Background(), turn, file), "Allow for this turn: Delete a file")
	design := agent.Permission{Title: "Delete design", Kind: "delete", Detail: "Home.ble", ForTurn: true}
	if got := p.answerAsked(t, p.askThrough(context.Background(), turn, design), "Deny: Delete design"); got != agent.Deny {
		t.Fatalf("answer=%v", got)
	}
}

func TestAllowForTheTurnDoesNotOutliveACancelledTurn(t *testing.T) {
	p := newPermissionPanel(t)
	turn := p.a.turnPermit(p.update, "turn-1")
	command := agent.Permission{Title: "Run a command", Kind: "execute", Detail: "ls", ForTurn: true}
	ctx, cancel := context.WithCancel(context.Background())
	p.answerAsked(t, p.askThrough(ctx, turn, command), "Allow for this turn: Run a command")
	cancel()
	answered := p.askThrough(ctx, turn, command)
	got := <-answered
	if got.decision != agent.Deny || !errors.Is(got.err, context.Canceled) {
		t.Fatalf("answer=%+v", got)
	}
}

func TestAllowForTheTurnAlsoAnswersTheWaitingRequestsOfThatKind(t *testing.T) {
	p := newPermissionPanel(t)
	ctx := context.Background()
	turn := p.a.turnPermit(p.update, "turn-1")
	command := agent.Permission{Title: "Run a command", Kind: "execute", Detail: "ls", ForTurn: true}
	edit := agent.Permission{Title: "Edit a file", Kind: "edit", Detail: "a.go", ForTurn: true}
	first := p.askThrough(ctx, turn, command)
	p.pump(t)
	second := p.askThrough(ctx, turn, command)
	p.pump(t)
	third := p.askThrough(ctx, turn, edit)
	p.pump(t)
	if err := p.tt.Click("Allow for this turn: Run a command"); err != nil {
		t.Fatal(err)
	}
	if a, b := <-first, <-second; a.decision != agent.AllowTurn || b.decision != agent.AllowOnce {
		t.Fatalf("answers=%+v %+v", a, b)
	}
	if len(p.a.agent.turn.Pending) != 1 || p.a.agent.turn.Pending[0].Request != edit {
		t.Fatalf("pending=%+v", p.a.agent.turn.Pending)
	}
	select {
	case got := <-third:
		t.Fatalf("the edit was answered: %+v", got)
	default:
	}
}

func TestACallWaitingForPermissionShowsAsTheQuestion(t *testing.T) {
	p := newPermissionPanel(t)
	p.a.agent.turn.Apply(agent.Event{Call: &agent.Call{ID: "c1", Name: "Bash", Kind: agent.KindCommand, Detail: "go test", Status: agent.ToolRunning}}, time.Now())
	answered := p.ask(context.Background(), agent.Permission{Title: "Run a command", Kind: "execute", Detail: "go test", CallID: "c1"})
	p.pump(t)
	if items := agentchat.Feed(p.a.agent.turn.Steps, true, false); len(items) != 0 {
		t.Fatalf("the call shows as running before it was allowed: %+v", items)
	}
	if err := p.tt.Click("Allow: Run a command"); err != nil {
		t.Fatal(err)
	}
	<-answered
	live := p.a.agent.turn.Steps
	if len(live) != 2 || live[0].Permission == nil || live[1].Call == nil || live[1].Asking {
		t.Fatalf("steps=%+v, want the answer then the call", live)
	}
}

func TestLiveBarShowsTheWaitingRequestWhenScrolledBack(t *testing.T) {
	p := newPermissionPanel(t)
	conversation := p.a.agent.conversation()
	conversation.Messages = append(conversation.Messages, agentchat.Message{Role: agentchat.RoleAgent, Text: strings.Repeat("Earlier work.\n\n", 60)})
	settle(p.tt)
	p.ask(context.Background(), agent.Permission{Title: "Run a command", Kind: "execute", Detail: "go test", ForTurn: true})
	p.pump(t)
	conversation.scrollState().ScrollTo(0, 0)
	settle(p.tt) // scrolls
	settle(p.tt) // shows the bar for where it scrolled to
	if !p.tt.HasText("Run go test") {
		t.Fatalf("no live bar over the scrolled transcript: %v", p.tt.Texts())
	}
	if err := p.tt.Click("Jump to the latest step"); err != nil {
		t.Fatal(err)
	}
	settle(p.tt)
	settle(p.tt)
	if scroll := conversation.scrollState(); scroll.Y() < scroll.MaxY() || p.tt.HasText("Run go test") {
		t.Fatalf("y=%v of %v, texts=%v", scroll.Y(), scroll.MaxY(), p.tt.Texts())
	}
}

func TestStopCancelsAPendingPermission(t *testing.T) {
	p := newPermissionPanel(t)
	ctx, cancel := context.WithCancel(context.Background())
	answered := p.ask(ctx, agent.Permission{Title: "Run ls", Kind: "execute", Detail: "ls"})
	p.pump(t)
	if !p.tt.HasText("Run ls") {
		t.Fatal("card missing")
	}
	cancel()
	if got := <-answered; !errors.Is(got.err, context.Canceled) || got.decision != agent.Deny {
		t.Fatalf("answer=%+v", got)
	}
	p.pump(t)
	if p.tt.HasText("Run ls") {
		t.Fatal("the card stayed after Stop")
	}
}

func TestPermissionAfterTheTurnEndedIsDenied(t *testing.T) {
	p := newPermissionPanel(t)
	p.a.agent.turnID = "another-turn"
	answered := p.ask(context.Background(), agent.Permission{Title: "Run ls"})
	p.pump(t)
	if got := <-answered; got.decision != agent.Deny || len(p.a.agent.turn.Pending) != 0 {
		t.Fatalf("answer=%+v pending=%d", got, len(p.a.agent.turn.Pending))
	}
}

type sentNotification struct{ id, title, body string }

// badge is the count the fake Dock badge shows.
var badge int

// fakeNotifications replaces the notification seams for the test.
func fakeNotifications(t *testing.T, background bool) *[]sentNotification {
	t.Helper()
	savedBackground, savedSend, savedBadge, savedUnseen := appInBackground, sendNotification, setBadge, unseenAgentAlerts
	t.Cleanup(func() {
		appInBackground, sendNotification, setBadge, unseenAgentAlerts = savedBackground, savedSend, savedBadge, savedUnseen
	})
	var sent []sentNotification
	unseenAgentAlerts = 0
	setBadge = func(n int) { badge = n }
	appInBackground = func() bool { return background }
	sendNotification = func(id, title, body string) { sent = append(sent, sentNotification{id, title, body}) }
	return &sent
}

func TestNotifiesWhenAppIsInBackground(t *testing.T) {
	sent := fakeNotifications(t, true)
	p := newPermissionPanel(t)
	p.ask(context.Background(), agent.Permission{Title: "Run ls"})
	p.pump(t)
	if len(*sent) != 1 || (*sent)[0].body != "Run ls" {
		t.Fatalf("question notifications=%+v", *sent)
	}
	p.a.finishAgent(context.Background(), p.a.agent.conversation(), "turn-1", "All set", nil)
	if len(*sent) != 2 || (*sent)[1].body != "Done." && (*sent)[1].body != "All set" {
		t.Fatalf("completion notifications=%+v", *sent)
	}
	if (*sent)[0].id != (*sent)[1].id {
		t.Fatal("notifications do not share an ID, so repeats would pile up")
	}
}

func TestBadgeCountsAlertsUntilTheAppIsActive(t *testing.T) {
	fakeNotifications(t, true)
	p := newPermissionPanel(t)
	p.ask(context.Background(), agent.Permission{Title: "Run ls"})
	p.pump(t)
	p.a.finishAgent(context.Background(), p.a.agent.conversation(), "turn-1", "All set", nil)
	if badge != 2 {
		t.Fatalf("badge=%d, want 2", badge)
	}
	clearAgentBadge()
	if badge != 0 {
		t.Fatalf("badge=%d after the app became active", badge)
	}
}

func TestNoNotificationWhileFocusedOrStopped(t *testing.T) {
	sent := fakeNotifications(t, false)
	p := newPermissionPanel(t)
	p.ask(context.Background(), agent.Permission{Title: "Run ls"})
	p.pump(t)
	p.a.finishAgent(context.Background(), p.a.agent.conversation(), "turn-1", "All set", nil)
	if len(*sent) != 0 || badge != 0 {
		t.Fatalf("notified while focused: %+v badge=%d", *sent, badge)
	}

	background := fakeNotifications(t, true)
	p = newPermissionPanel(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p.a.finishAgent(ctx, p.a.agent.conversation(), "turn-1", "", nil)
	if len(*background) != 0 {
		t.Fatalf("notified after Stop: %+v", *background)
	}
}

func TestAnsweringAPermissionLeavesATraceStep(t *testing.T) {
	p := newPermissionPanel(t)
	p.ask(context.Background(), agent.Permission{Title: "Run ls", Detail: "ls -la", Parent: "task-1"})
	p.pump(t)
	if err := p.tt.Click("Deny: Run ls"); err != nil {
		t.Fatal(err)
	}
	live := p.a.agent.turn.Steps
	want := agentchat.PermissionTrace{Title: "Run ls", Detail: "ls -la", Parent: "task-1", Decision: agent.Deny}
	if len(live) == 1 && live[0].Permission != nil {
		want.Took = live[0].Permission.Took
	}
	if len(live) != 1 || live[0].Permission == nil || *live[0].Permission != want || live[0].Said() {
		t.Fatalf("steps=%+v", live)
	}
}

func TestLiveStatusNamesARequestWithNoAction(t *testing.T) {
	var p agentPanel
	p.turn.Ask(agentchat.NewQuestion(agent.Permission{Title: "Use the tool"}, agentchat.Allowance{}, time.Now()))
	if got := p.liveStatus(); !got.blocked || got.detail != "Use the tool" {
		t.Fatalf("status %+v", got)
	}
}
