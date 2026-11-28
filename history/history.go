// Package history defines the physical history sink used by the router and
// an in-memory implementation for headless tests. It has no MyGo dependency.
package history

import "less-router/core"

// ChangeKind aliases the core kind so adapters and router subscribers agree.
type ChangeKind = core.ChangeKind

const (
	ChangePush    = core.ChangePush
	ChangeReplace = core.ChangeReplace
	ChangeBack    = core.ChangeBack
	ChangeForward = core.ChangeForward
	ChangeGo      = core.ChangeGo
)

// Change aliases the core frame-time notification.
type Change = core.Change

// History is the minimal interface the router needs: read the current
// location, push/replace, move back or forward, and poll a frame-time change
// notification. No goroutine subscription is required.
type History interface {
	Current() core.Location
	Push(core.Location) error
	Replace(core.Location) error
	Go(delta int) error
	TakeChange() (Change, bool)
}
