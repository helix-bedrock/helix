package player

import (
	"strings"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// playlistPositionTag is where BDS keeps the slot of the playlist chest the jukebox
// last took a disc from.
const playlistPositionTag = "PlaylistPosition"

// playlistWaitTicks is how long, matching BDS, a jukebox waits after playing its whole
// playlist before it starts again, unless the chest's items change first.
const playlistWaitTicks = 200

// playlist is a jukebox's playlist state, matching BDS 1.26.70: a jukebox with a
// chest, trapped chest or copper chest on top plays the discs in it one after another.
type playlist struct {
	// position is the slot the disc playing came from, when has is set.
	position int32
	has      bool
	// played counts the discs started in this round, and total is how many make a
	// round: the discs in the chest after the first swap, plus the one taken.
	played, total int
	// snapshot is the chest's items when the last round ended; while they stay the
	// same the jukebox waits wait more ticks.
	snapshot []ItemStack
	wait     int32
}

// reset forgets the round and the wait, keeping the position.
func (l *playlist) reset() {
	l.played, l.total, l.snapshot, l.wait = 0, 0, nil, 0
}

// playlistSource returns the slots of the playlist chest on top of the jukebox at
// pos, or nil. Chests, trapped chests and copper chests are BDS's vanilla playlist
// sources; a double chest gives both halves, the lead's first.
func (e *jukeboxEntity) playlistSource(r *world.Region, pos cube.Pos) *Inventory {
	above := pos.Add(cube.Pos{0, 1, 0})
	b, ok := r.Block(above, 0)
	if !ok {
		return nil
	}
	switch chestKindOf(e.s.reg.Blocks.Name(b)) {
	case chestPlain, chestTrapped, chestCopper:
	default:
		return nil
	}
	c := e.s.chestAt(r, above)
	if c == nil {
		return nil
	}
	return c.Inventory(r)
}

// isDisc reports whether an item is a music disc a jukebox plays.
func (e *jukeboxEntity) isDisc(s ItemStack) bool {
	if s.Empty() {
		return false
	}
	_, ok := e.s.discs[s.Name]
	return ok
}

// playlistTick is BDS's playlist step of the jukebox tick, run while no disc plays:
// the next disc in the chest on top, after the last one taken and wrapping round, is
// swapped with the jukebox's own (the finished disc goes back into that slot) and
// starts. With no disc in the chest, a finished disc in the jukebox plays again.
// After a whole round the jukebox waits 10 seconds, or until the chest changes.
func (e *jukeboxEntity) playlistTick(r *world.Region, pos cube.Pos) {
	inv := e.playlistSource(r, pos)
	if inv == nil {
		e.list.reset()
		return
	}
	if e.list.snapshot != nil {
		if e.sameAsSnapshot(inv) {
			e.list.wait--
			if e.list.wait > 0 {
				return
			}
		}
		e.list.reset()
	}
	size := inv.Size()
	slot := -1
	start := int32(-1)
	if e.list.has {
		start = e.list.position
	}
	for i := 1; i <= size; i++ {
		at := int((int64(start) + int64(i)) % int64(size))
		if at < 0 {
			at += size
		}
		if e.isDisc(inv.Item(at)) {
			slot = at
			break
		}
	}
	var disc ItemStack
	switch {
	case slot >= 0:
		disc = inv.Item(slot)
		e.list.position, e.list.has = int32(slot), true //nolint:gosec // a chest has at most 54 slots
		old := e.record
		inv.SetItem(slot, old)
	case e.isDisc(e.record):
		// No disc in the chest: BDS starts the jukebox's own disc again.
		disc = e.record
		e.list.has = false
	default:
		e.list.has = false
		e.list.reset()
		return
	}
	if e.list.played == 0 {
		e.list.total = 1
		for i := range size {
			if e.isDisc(inv.Item(i)) {
				e.list.total++
			}
		}
	}
	e.insert(r, pos, disc)
	e.announce()
	e.list.played++
	if e.list.played >= e.list.total {
		e.list.played, e.list.total = 0, 0
		e.list.wait = playlistWaitTicks
		e.list.snapshot = inv.Items()
	}
}

// sameAsSnapshot reports whether the chest holds what it held when the round ended.
func (e *jukeboxEntity) sameAsSnapshot(inv *Inventory) bool {
	if inv.Size() != len(e.list.snapshot) {
		return false
	}
	for i, s := range e.list.snapshot {
		if !sameStack(s, inv.Item(i)) {
			return false
		}
	}
	return true
}

// announce shows "Now playing" to the players hearing the jukebox, as BDS does when a
// playlist starts a disc.
func (e *jukeboxEntity) announce() {
	disc, ok := e.s.discs[e.record.Name]
	if !ok {
		return
	}
	for p := range e.hearing {
		p.send(&packet.Text{
			TextType: packet.TextTypeJukeboxPopup, NeedsTranslation: true, Message: nowPlaying,
			Parameters: []string{"%item.record_" + strings.TrimPrefix(disc.Sound, discSoundPrefix) + ".desc"},
		})
		p.flush()
	}
}
