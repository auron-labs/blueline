package editor

// change_review.go steps through the top-level layers the latest agent turn
// changed, each compared with how it was before the turn, to keep or revert.

import (
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"blueline/internal/textfmt"
	"blueline/internal/toolhost"
	"context"
	"fmt"
	"log/slog"
	"path/filepath"

	"github.com/auron-labs/mygo/framework/logging"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// changeReview is the review of one reply's changes. It is kept with the
// conversation, so closing the comparison and opening it again continues it.
type changeReview struct {
	items []reviewItem
	at    int // the item compared
}

type reviewItem struct {
	path   string // the design
	before *ble.Document
	layer  ble.LayerChange
	kept   bool
	done   bool // kept or reverted, so stepping past it is not needed
}

// reviewItems are the layers to review in changes.
func reviewItems(changes []toolhost.Change) []reviewItem {
	var items []reviewItem
	for _, change := range changes {
		for _, layer := range change.Layers {
			items = append(items, reviewItem{path: change.Path, before: change.Before, layer: layer})
		}
	}
	return items
}

// next is the first item after the current one, wrapping round, that is not
// done, or -1.
func (r *changeReview) next() int {
	for n := 1; n <= len(r.items); n++ {
		if i := (r.at + n) % len(r.items); !r.items[i].done {
			return i
		}
	}
	return -1
}

// reviewButton starts or resumes the review of the conversation's latest
// changes. It is not offered while a turn may still change the designs.
func (a *editorApp) reviewButton(conversation *agentConversation, changes []toolhost.Change) {
	n := len(reviewItems(changes))
	if n == 0 {
		return
	}
	ui.Show(live(func() bool { return !a.panel().running && !a.agentBusyElsewhere() }), func() {
		components.Button("Review "+textfmt.Count(n, "change", "changes"), components.ButtonSecondary).
			Style(style.AlignSelf(style.Start)).
			OnClick(act(func() {
				if conversation.review == nil {
					conversation.review = &changeReview{items: reviewItems(changes)}
				}
				r := conversation.review
				at := r.at
				if r.items[at].done {
					at = max(r.next(), 0)
				}
				a.showReview(r, at)
			}))
	})
}

// showReview opens the design of item i and compares its layer with how it was
// before the turn.
func (a *editorApp) showReview(r *changeReview, i int) {
	item := r.items[i]
	shown := a.showDesign(item.path)
	if shown == nil {
		return
	}
	a.endReview()
	r.at = i
	cv := shown.cv
	cv.clearOutlines()
	cv.compare.stop()
	cv.Sel = nil
	item.before.KeepView(cv.Doc)
	cv.compare = compareMode{
		path: item.layer.ID, position: 50, review: r, fit: true,
		before: item.before, laid: item.before.Layout(cv.Measurer()),
	}
}

// endReview closes the review comparison in whichever design shows it.
func (a *editorApp) endReview() {
	editors := []*editorApp{a}
	if a.space != nil {
		editors = a.space.editors
	}
	for _, e := range editors {
		if e.cv.compare.review != nil {
			e.cv.compare.stop()
		}
	}
}

// reviewReverted reports whether the compared layer is as it was before the
// turn, which a revert or undoing the change by hand leaves it.
func (cv *canvas) reviewReverted() bool {
	m := &cv.compare
	if m.review == nil {
		return false
	}
	if version := cv.LayoutGen() + 1; version != m.checked {
		item := m.review.items[m.review.at]
		same, err := ble.SameLayer(item.before, cv.Doc, item.layer.ID)
		if err != nil {
			logging.ReportUnexpected(context.Background(), slog.Default(), "canvas.reviewReverted", "editor", fmt.Errorf("review %s: %w", item.path, err))
		}
		m.checked, m.reverted = version, same
	}
	return m.reverted
}

// decideReview keeps or reverts the compared layer and moves to the next one
// still to decide, ending the review after the last.
func (a *editorApp) decideReview(revert bool) {
	r := a.cv.compare.review
	item := &r.items[r.at]
	if revert {
		if err := a.cv.WS.RevertLayer(item.before, item.layer.ID); err != nil {
			a.cv.showError(err)
			return
		}
	}
	item.kept, item.done = !revert, true
	if i := r.next(); i >= 0 {
		a.showReview(r, i)
		return
	}
	a.cv.compare.stop()
	a.cv.Status = "All changes reviewed"
}

// reviewBar steps through the review and decides the layer compared.
func (a *editorApp) reviewBar() {
	m := &a.cv.compare
	r := m.review
	step := func(by int) func() {
		return act(func() { a.showReview(r, (r.at+by+len(r.items))%len(r.items)) })
	}
	one := func() bool { return len(r.items) < 2 }
	components.IconButton(lucide.ChevronLeft(), "Previous change", components.IconButtonPlain).Disabled(live(one)).OnClick(step(-1))
	ui.Text(live(func() string {
		if m.review == nil {
			return ""
		}
		item := r.items[r.at]
		return fmt.Sprintf("%s · %s %s · %d of %d", docpath.Title(filepath.Base(item.path)), item.layer.Name, item.layer.Status, r.at+1, len(r.items))
	})).Style(style.FontSize(13), style.SingleLine(true), style.MinWidth(0), style.Shrink(1), style.MaxWidth(360), style.Padding(0, 6))
	components.IconButton(lucide.ChevronRight(), "Next change", components.IconButtonPlain).Disabled(live(one)).OnClick(step(1))

	reverted := live(a.cv.reviewReverted)
	kept := live(func() bool { return m.review != nil && r.items[r.at].kept && !a.cv.reviewReverted() })
	ui.DynamicOn(reverted, func(reverted bool) {
		label := "Revert"
		if reverted {
			label = "Reverted"
		}
		components.Button(label, components.ButtonSecondary).Disabled(reverted).
			OnClick(act(func() { a.decideReview(true) }))
	})
	ui.DynamicOn(kept, func(kept bool) {
		label := "Keep"
		if kept {
			label = "Kept"
		}
		components.Button(label, components.ButtonPrimary).Disabled(live(func() bool { return kept || a.cv.reviewReverted() })).
			OnClick(act(func() { a.decideReview(false) }))
	})
}
