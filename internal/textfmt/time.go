package textfmt

import (
	"time"

	"github.com/dustin/go-humanize"
)

// Ago words how long before now t was from units, a table in the form
// humanize.CustomRelTime takes, ascending by D. It reports false when t is at
// least the last unit's D ago, for the caller to name the date instead. A t
// after now reads as now.
func Ago(t, now time.Time, units []humanize.RelTimeMagnitude) (string, bool) {
	if t.After(now) {
		t = now
	}
	if now.Sub(t) >= units[len(units)-1].D {
		return "", false
	}
	return humanize.CustomRelTime(t, now, "", "", units), true
}

// Date is t's day as "Jan 2", with the year when it is not now's: "Jan 2,
// 2006". Both are read in now's location.
func Date(t, now time.Time) string {
	t = t.In(now.Location())
	if t.Year() == now.Year() {
		return t.Format("Jan 2")
	}
	return t.Format("Jan 2, 2006")
}

// SameDay reports whether t falls on now's calendar day, in now's location.
func SameDay(t, now time.Time) bool {
	ty, tm, td := t.In(now.Location()).Date()
	ny, nm, nd := now.Date()
	return ty == ny && tm == nm && td == nd
}
