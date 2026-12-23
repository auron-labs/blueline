// Package poll waits for a condition that nothing signals, such as another
// process starting to listen on a socket or letting go of a lock.
package poll

import (
	"context"
	"time"
)

// Until calls done at once and then at each tick of every until it returns
// true. It returns nil then, or the cause of ctx ending first.
func Until(ctx context.Context, every time.Duration, done func() bool) error {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for !done() {
		select {
		case <-ctx.Done():
			return context.Cause(ctx) //nolint:wrapcheck // the caller's own context
		case <-tick.C:
		}
	}
	return nil
}
