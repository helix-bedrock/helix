package player

import (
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

// playlistReportCap is how many played discs, matching BDS, one player is told about at
// the end of a round.
const playlistReportCap = 28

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
	// discs are the discs started since the last report, in order.
	discs []ItemStack
}

// reset forgets the round, the wait and the discs played, keeping the position.
func (l *playlist) reset() {
	l.played, l.total, l.snapshot, l.wait, l.discs = 0, 0, nil, 0, nil
}

// playlistSource returns the slots of the playlist chest on top of the jukebox at
// pos, or nil. Chests, trapped chests and copper chests are BDS's vanilla playlist
// sources. As in BDS, half of a double chest is not one: only a single chest is.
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
	if c == nil || c.paired {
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
// After a whole round the players near are told which discs played, and the jukebox
// waits 10 seconds, or until the chest changes. BDS shows no "now playing" popup for
// a disc the playlist starts: that is only for streamed discs, which Helix has none of.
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
		// Nothing to play: BDS reports the discs played so far as it stops.
		e.list.has = false
		e.report(r, pos)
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
	e.list.played++
	e.list.discs = append(e.list.discs, disc)
	if e.list.played >= e.list.total {
		e.report(r, pos)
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
		if !s.Same(inv.Item(i)) {
			return false
		}
	}
	return true
}

// report tells the players near the jukebox which discs it played since the last
// report, as BDS does at the end of a round and when the playlist stops, and forgets
// them. Each disc is listed with its playback state; Helix streams no music, so it is
// the state BDS gives when it has no music service. BDS lists a disc by its
// description in the player's language, falling back to the sound's name; Helix has no
// translations, so it uses the sound's name.
func (e *jukeboxEntity) report(r *world.Region, pos cube.Pos) {
	pk := e.playlistReport()
	e.list.discs = nil
	if pk == nil {
		return
	}
	centre := blockCenter(pos)
	reach := float32(e.s.server.viewDistance*blocksInChunk + jukeboxExtraReach)
	e.near = r.AppendEntitiesIn(e.near[:0], centre[0]-reach, centre[2]-reach, centre[0]+reach, centre[2]+reach)
	for _, o := range e.near {
		if p, ok := o.Owner().(*Player); ok && p.hearsAt(centre) {
			p.send(pk)
			p.flush()
		}
	}
	clear(e.near)
}

// playlistReport is the report of the discs played, or nil when there are none.
func (e *jukeboxEntity) playlistReport() *packet.ClientboundMusicPlaybackFailure {
	var pk packet.ClientboundMusicPlaybackFailure
	for _, s := range e.list.discs {
		disc, ok := e.s.discs[s.Name]
		if !ok || len(pk.Failures) >= playlistReportCap {
			continue
		}
		pk.Failures = append(pk.Failures, packet.MusicPlaybackFailure{State: packet.MusicPlaybackStatePending, Description: disc.Sound})
	}
	if len(pk.Failures) == 0 {
		return nil
	}
	return &pk
}
