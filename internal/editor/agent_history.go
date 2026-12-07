package editor

// Agent conversations are saved under the app's configuration directory, keyed
// by project, so they survive restarts without being written into a project
// folder where `.blueline/` discovery or version control could pick them up. A
// conversation outside a project is keyed by its design's path.

import (
	"blueline/internal/agent"
	"blueline/internal/appdata"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/auron-labs/mygo/framework/logging"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/ui"
)

type storedConversation struct {
	Created  time.Time       `json:"created"`
	Updated  time.Time       `json:"updated"`
	Messages []storedMessage `json:"messages"`
	// Session is the agent session the conversation continues, and Provider the
	// agent it belongs to.
	Session  string `json:"session,omitempty"`
	Provider string `json:"provider,omitempty"`
}

type storedMessage struct {
	Role  string        `json:"role"`
	Text  string        `json:"text"`
	Steps []storedStep  `json:"steps,omitempty"`
	Took  time.Duration `json:"took,omitempty"`
	At    time.Time     `json:"at,omitzero"`
	Usage agent.Usage   `json:"usage,omitzero"`
	Ended string        `json:"ended,omitempty"`
	Error string        `json:"error,omitempty"`
}

type storedStep struct {
	Text    string        `json:"text,omitempty"`
	Thought bool          `json:"thought,omitempty"`
	Took    time.Duration `json:"took,omitempty"`
	Call    *agent.Call   `json:"call,omitempty"`

	Plan       []agent.PlanEntry     `json:"plan,omitempty"`
	Notice     *agent.Notice         `json:"notice,omitempty"`
	Permission *agentPermissionTrace `json:"permission,omitempty"`
}

var conversationFile = regexp.MustCompile(`^[0-9a-f]{16}\.json$`)

func newConversationID() string {
	raw := make([]byte, 8)
	if _, err := rand.Read(raw); err != nil {
		panic(err)
	}
	return hex.EncodeToString(raw)
}

// agentHistoryDir is where the current project's (or standalone design's)
// conversations are saved, or "" when there is nowhere to keep them.
func (a *editorApp) agentHistoryDir() string {
	scope := ""
	if project := a.activeProject(); project != nil {
		scope = project.Path
	} else if a.doc != nil {
		scope = a.doc.Path()
	}
	if scope == "" {
		return ""
	}
	base, err := appdata.Dir()
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "editorApp.agentHistoryDir", "editor", fmt.Errorf("agent: conversation history unavailable: %w", err))
		return ""
	}
	sum := sha256.Sum256([]byte(scope))
	return filepath.Join(base, "conversations", hex.EncodeToString(sum[:16]))
}

// syncAgentScope loads the saved conversations of the project the panel now
// belongs to. It waits while a turn runs so its output reaches the
// conversation that started it.
func (a *editorApp) syncAgentScope() {
	p := a.panel()
	dir := a.agentHistoryDir()
	if p.running || dir == p.scope {
		return
	}
	for _, conversation := range p.conversations {
		conversation.endSession()
	}
	p.scope, p.conversations, p.selected = dir, loadConversations(dir), ""
	p.historyOpen = false
}

// loadConversations reads every saved conversation in dir. One that cannot be
// read is logged and skipped.
func loadConversations(dir string) []*agentConversation {
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			logging.ReportUnexpected(context.Background(), slog.Default(), "loadConversations", "editor", fmt.Errorf("agent: reading conversations: %w", err))
		}
		return nil
	}
	var conversations []*agentConversation
	for _, entry := range entries {
		if !conversationFile.MatchString(entry.Name()) {
			continue
		}
		conversation, err := readConversation(filepath.Join(dir, entry.Name()))
		if err != nil {
			logging.ReportUnexpected(context.Background(), slog.Default(), "loadConversations", "editor", fmt.Errorf("agent: skipping saved conversation %s: %w", entry.Name(), err))
			continue
		}
		conversations = append(conversations, conversation)
	}
	return conversations
}

func readConversation(path string) (*agentConversation, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // G304: reads the file the agent turn named inside the project
	if err != nil {
		return nil, fmt.Errorf("read agent conversation: %w", err)
	}
	var stored storedConversation
	if err := json.Unmarshal(raw, &stored); err != nil {
		return nil, fmt.Errorf("decode agent conversation: %w", err)
	}
	conversation := &agentConversation{
		id:       strings.TrimSuffix(filepath.Base(path), ".json"),
		dir:      filepath.Dir(path),
		created:  stored.Created,
		updated:  stored.Updated,
		messages: make([]agentMessage, len(stored.Messages)),
		session:  stored.Session, sessionProvider: stored.Provider,
	}
	for i, message := range stored.Messages {
		if message.Role != "You" && message.Role != "Agent" {
			return nil, fmt.Errorf("message %d has role %q", i, message.Role)
		}
		conversation.messages[i] = agentMessage{Role: message.Role, Text: message.Text, took: message.Took, at: message.At, usage: message.Usage, ended: agentEnd(message.Ended), endErr: message.Error}
		for _, step := range message.Steps {
			conversation.messages[i].Steps = append(conversation.messages[i].Steps, agentStep{text: step.Text, thought: step.Thought, took: step.Took, call: step.Call, plan: step.Plan, notice: step.Notice, permission: step.Permission})
		}
	}
	return conversation, nil
}

// save writes the conversation if it is kept and has messages. Only the
// transcript is stored; an attached file appears as its file name, so the
// file itself is never copied.
func (c *agentConversation) save(ctx context.Context) {
	if c.dir == "" || len(c.messages) == 0 {
		return
	}
	c.updated = time.Now()
	stored := storedConversation{Created: c.created, Updated: c.updated, Messages: make([]storedMessage, len(c.messages)), Session: c.session, Provider: c.sessionProvider}
	for i, message := range c.messages {
		stored.Messages[i] = storedMessage{Role: message.Role, Text: message.Text, Took: message.took, At: message.at, Usage: message.usage, Ended: string(message.ended), Error: message.endErr}
		for _, step := range message.Steps {
			stored.Messages[i].Steps = append(stored.Messages[i].Steps, storedStep{Text: step.text, Thought: step.thought, Took: step.took, Call: step.call, Plan: step.plan, Notice: step.notice, Permission: step.permission})
		}
	}
	if err := writeStoredConversation(filepath.Join(c.dir, c.id+".json"), stored); err != nil {
		logging.ReportUnexpected(context.WithoutCancel(ctx), slog.Default(), "agentConversation.save", "editor", fmt.Errorf("agent: saving conversation: %w", err))
	}
}

func writeStoredConversation(path string, stored storedConversation) error {
	raw, err := json.Marshal(stored)
	if err != nil {
		return fmt.Errorf("encode agent conversation: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create agent history dir: %w", err)
	}
	return appdata.WriteFileAtomic(path, raw, 0o600)
}

// removeConversation deletes a saved conversation; removing the current one
// leaves an empty panel.
func (a *editorApp) removeConversation(id string) {
	p := a.panel()
	conversation := p.find(id)
	if p.running || conversation == nil {
		return
	}
	if conversation.dir != "" {
		if err := os.Remove(filepath.Join(conversation.dir, id+".json")); err != nil && !errors.Is(err, os.ErrNotExist) {
			logging.ReportUnexpected(context.Background(), slog.Default(), "editorApp.removeConversation", "editor", fmt.Errorf("agent: removing conversation: %w", err))
			p.notice = "Could not remove the conversation."
			return
		}
	}
	conversation.endSession()
	p.conversations = slices.DeleteFunc(p.conversations, func(c *agentConversation) bool { return c.id == id })
	if p.selected == id {
		p.selected = ""
		p.newConversation()
	}
}

func (c *agentConversation) title() string {
	for _, message := range c.messages {
		if message.Role != "You" {
			continue
		}
		first, _, _ := strings.Cut(strings.TrimSpace(message.Text), "\n")
		words := strings.Fields(first)
		title := strings.Join(words, " ")
		if runes := []rune(title); len(runes) > 40 {
			title = strings.TrimSpace(string(runes[:40])) + "…"
		}
		if title != "" {
			return title
		}
	}
	return "New conversation"
}

func relativeTime(t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d/time.Hour))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d/(24*time.Hour)))
	}
	return t.Format("Jan 2, 2006")
}

// conversationMenu is the row at the top of the panel: the current
// conversation, opening the earlier ones, and New.
func (a *editorApp) conversationMenu(c *ui.Context, colors agentPalette) {
	p := a.panel()
	title, chevron := p.conversation().title(), lucide.ChevronDown()
	if p.historyOpen {
		title, chevron = "Conversations", lucide.ChevronUp()
	}
	ui.Row(c.Key("agent-history")).FillWidth().Height(44).Padding(0, 8, 0, 16).Gap(6).AlignItems(ui.Center).Border(1, colors.line).BorderWidth(0, 0, 1, 0).Children(func() {
		components.Button(c.Key("toggle"), "", components.ButtonGhost).Label("Agent conversations").Disabled(p.running).MinWidth(0).Shrink(1).Height(28).Padding(0, 6, 0, 0).Radius(6).Justify(ui.Start).
			OnClick(func() { p.historyOpen = !p.historyOpen }).Children(func() {
			ui.Row(c).MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
				components.Icon(c, lucide.Sparkles()).Size(16, 16).TextColor(colors.muted)
				components.Text(c, title).FontSize(13).FontWeight(500).TextColor(colors.text).MinWidth(0).Shrink(1).SingleLine()
				components.Icon(c, chevron).Size(14, 14).TextColor(colors.muted)
			})
		})
		ui.Row(c).Grow(1)
		agentIconButton(c, colors, lucide.SquarePen(), "New conversation").Disabled(p.running).OnClick(p.newConversation)
	})
}

// conversationList lists the saved conversations, newest first and grouped by
// day, in place of the transcript.
func (a *editorApp) conversationList(c *ui.Context, colors agentPalette) {
	p := a.panel()
	current := p.conversation()
	ordered := slices.Clone(p.conversations)
	slices.SortStableFunc(ordered, func(x, y *agentConversation) int { return y.updated.Compare(x.updated) })
	now := time.Now()
	today := func(t time.Time) bool { return sameDay(t, now) }
	ui.Scroll(c.Key("agent-conversations")).Grow(1).FillWidth().Padding(8, 16).Children(func() {
		ui.Column(c).FillWidth().Gap(16).Children(func() {
			for _, group := range []struct {
				title string
				match func(*agentConversation) bool
			}{
				{"Today", func(x *agentConversation) bool { return today(x.updated) }},
				{"Earlier", func(x *agentConversation) bool { return !today(x.updated) }},
			} {
				var rows []*agentConversation
				for _, conversation := range ordered {
					if group.match(conversation) {
						rows = append(rows, conversation)
					}
				}
				if len(rows) == 0 {
					continue
				}
				ui.Column(c.Key(group.title)).FillWidth().Gap(2).Children(func() {
					components.Text(c, group.title).FontSize(12).TextColor(colors.muted).Padding(0, 8, 4)
					for _, conversation := range rows {
						a.conversationRow(c, colors, conversation, conversation.id == current.id, now)
					}
				})
			}
		})
	})
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Local().Date()
	by, bm, bd := b.Local().Date()
	return ay == by && am == bm && ad == bd
}

func (a *editorApp) conversationRow(c *ui.Context, colors agentPalette, conversation *agentConversation, current bool, now time.Time) {
	p := a.panel()
	row := ui.Row(c.Key("conversation-" + conversation.id)).FillWidth().Height(32).Radius(6).AlignItems(ui.Center)
	titleColor, weight := colors.secondary, 400
	if current {
		row.Background(colors.raised)
		titleColor, weight = colors.text, 500
	}
	// Remove shows on the current row and the one under the pointer; the
	// others show their age in its place.
	removable := current || row.Hovered()
	row.Children(func() {
		components.Button(c.Key("open"), "", components.ButtonGhost).Grow(1).MinWidth(0).Height(32).Padding(0, 8).TextAlign(ui.Start).Label("Open conversation " + conversation.title()).OnClick(func() {
			if p.selected != conversation.id {
				p.endSession()
			}
			p.selected, p.historyOpen = conversation.id, false
		}).Children(func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				components.Text(c, conversation.title()).FontSize(13).FontWeight(weight).TextColor(titleColor).Grow(1).MinWidth(0).SingleLine()
				if !removable {
					components.Text(c, conversationAge(conversation.updated, now)).FontSize(12).TextColor(colors.muted).SingleLine()
				}
			})
		})
		if removable {
			components.IconButton(c.Key("remove"), lucide.X(), "Remove conversation "+conversation.title(), components.IconButtonPlain).Size(28, 28).TextColor(colors.muted).OnClick(func() { a.removeConversation(conversation.id) })
		}
	})
}

// conversationAge is how long ago a conversation was last active, compactly:
// "now", "12m", "3h", "2d", then the date.
func conversationAge(t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
	case t.Year() == now.Year():
		return t.Local().Format("Jan 2")
	}
	return t.Local().Format("Jan 2, 2006")
}

// agentIconButton is a 28pt icon button of the agent panel's header.
func agentIconButton(c *ui.Context, colors agentPalette, icon *ui.SVG, label string) ui.Element {
	return components.IconButton(c, icon, label, components.IconButtonPlain).Size(28, 28).Radius(6).TextColor(colors.secondary)
}

// outlinedIconButton is a 28pt icon button with an outlined face.
func outlinedIconButton(c *ui.Context, colors chromePalette, icon *ui.SVG, label string) ui.Element {
	return components.IconButton(c, icon, label, components.IconButtonPlain).Size(28, 28).Radius(6).Border(1, colors.border)
}
