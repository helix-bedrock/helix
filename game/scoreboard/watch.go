package scoreboard

import "slices"

// ChangeKind is what a Change did.
type ChangeKind uint8

// The kinds of change.
const (
	// ObjectiveAdded is a new objective: Objective.
	ObjectiveAdded ChangeKind = iota
	// ObjectiveRemoved is an objective taken away, after a ScoreReset for each of its
	// scores: Objective. A slot that showed it is emptied without a DisplayCleared change.
	ObjectiveRemoved
	// DisplaySet is a slot now showing an objective: Slot, Objective, Order, and Scores,
	// all the objective's scores.
	DisplaySet
	// DisplayCleared is a slot no longer showing an objective: Slot, Objective.
	DisplayCleared
	// ScoreSet is a score set or changed: Objective, and Scores with the one score.
	ScoreSet
	// ScoreReset is a score taken away: Objective, Identity.
	ScoreReset
	// IdentityAdded is a key given its identity number: Identity.
	IdentityAdded
	// IdentityRemoved is an identity forgotten once it held no score, or removed: Identity.
	IdentityRemoved
	// IdentityClaimed is a fake player turned into a player who joined with its name,
	// keeping its number and scores: Identity (the player's key), and Displayed when it has
	// a score in a shown objective.
	IdentityClaimed
)

// Change is one change to a board, told to watchers in the order the changes happened.
type Change struct {
	// Kind is what changed; it says which other fields are set.
	Kind ChangeKind
	// Objective is the objective changed.
	Objective Objective
	// Slot is the display slot of DisplaySet and DisplayCleared.
	Slot Slot
	// Order is the sort order of DisplaySet.
	Order SortOrder
	// Displayed says the objective is shown in some slot after the change (ScoreSet,
	// ScoreReset), or the claimed identity has a score in a shown objective
	// (IdentityClaimed): only then do clients need to hear of it.
	Displayed bool
	// Identity is the identity of ScoreReset, IdentityAdded, IdentityRemoved and
	// IdentityClaimed.
	Identity Identity
	// Scores are the scores of ScoreSet and DisplaySet.
	Scores []Score
}

// watcher is one function told of changes.
type watcher struct{ fn func(Change) }

// Watch tells fn every change from now on, in order, until the returned function is
// called. fn runs while the board is locked: it must not call the board, and should only
// queue work (send packets). Runs: anywhere.
func (b *Board) Watch(fn func(Change)) (stop func()) {
	if fn == nil {
		return func() {}
	}
	w := &watcher{fn: fn}
	b.mu.Lock()
	b.watchers = append(b.watchers, w)
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		b.watchers = slices.DeleteFunc(b.watchers, func(x *watcher) bool { return x == w })
		b.mu.Unlock()
	}
}

// Shown is a display slot in use, with its objective and all the objective's scores.
type Shown struct {
	// Slot is the display slot.
	Slot Slot
	// Order is the slot's sort order.
	Order SortOrder
	// Objective is the objective shown.
	Objective Objective
	// Scores are all its scores.
	Scores []Score
}

// View runs fn once with every slot in use (BDS's order: list, sidebar, belowname, then
// any other slot a world file held), with the board locked so no change is told
// while fn runs: what a joining player is sent, so it neither misses a change nor gets one
// before the state. fn must not call the board. Runs: anywhere.
func (b *Board) View(fn func(shown []Shown)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	slots := b.slotsLocked()
	shown := make([]Shown, 0, len(slots))
	for _, s := range slots {
		d := b.display[s]
		o := b.byName[d.Objective]
		shown = append(shown, Shown{Slot: s, Order: d.Order, Objective: o.Objective, Scores: b.scoresLocked(o)})
	}
	fn(shown)
}

// changed marks the board unsaved and tells the watchers. Runs under mu.
func (b *Board) changed(c Change) {
	b.dirty = true
	if c.Kind == ScoreSet || c.Kind == ScoreReset {
		c.Displayed = b.displayedLocked(c.Objective.Name)
	}
	for _, w := range b.watchers {
		w.fn(c)
	}
}
