package editor

import (
	"blueline/internal/agent"
	"blueline/internal/ble"
	"context"
	"errors"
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
	a.agent.running, a.agent.turn = true, "turn-1"
	tt := ui.NewTester(func(c *ui.Context) { applyAppearance(c); a.agentView(c) }, 300, 720)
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
	p.tt.Frame()
}

type permissionAnswer struct {
	decision agent.Decision
	err      error
}

func (p *permissionPanel) ask(ctx context.Context, request agent.Permission) <-chan permissionAnswer {
	answered := make(chan permissionAnswer, 1)
	go func() {
		decision, err := p.a.askAgentPermission(ctx, p.update, "turn-1", request)
		answered <- permissionAnswer{decision, err}
	}()
	return answered
}

func TestAgentPanelAsksBeforeActing(t *testing.T) {
	request := agent.Permission{Title: "Run rm -rf build", Kind: "execute", Detail: "rm -rf build", CanAlways: true}
	for _, tc := range []struct {
		click string
		want  agent.Decision
	}{
		{"Allow once: Run rm -rf build", agent.AllowOnce},
		{"Deny: Run rm -rf build", agent.Deny},
		{"Always allow for this turn: Run rm -rf build", agent.AllowAlways},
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
			p.tt.Frame()
			if p.tt.HasText("Needs your OK") || len(p.a.agent.pending) != 0 {
				t.Fatal("the card stayed after the answer")
			}
		})
	}
}

func TestAgentPanelOffersAlwaysOnlyWhenTheProviderDoes(t *testing.T) {
	p := newPermissionPanel(t)
	p.ask(context.Background(), agent.Permission{Title: "Delete design", Detail: "Old.ble"})
	p.pump(t)
	if err := p.tt.Click("Always allow for this turn: Delete design"); err == nil {
		t.Fatal("offered Always allow without a provider option")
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
	p.a.agent.turn = "another-turn"
	answered := p.ask(context.Background(), agent.Permission{Title: "Run ls"})
	p.pump(t)
	if got := <-answered; got.decision != agent.Deny || len(p.a.agent.pending) != 0 {
		t.Fatalf("answer=%+v pending=%d", got, len(p.a.agent.pending))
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
	live := p.a.agent.live
	want := agentPermissionTrace{Title: "Run ls", Detail: "ls -la", Parent: "task-1", Decision: agent.Deny}
	if len(live) != 1 || live[0].permission == nil || *live[0].permission != want || live[0].said() {
		t.Fatalf("steps=%+v", live)
	}
}
