package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// This file is the allay's own: it hears note blocks and brings its items there, dances to music and
// doubles when it is given a shard while it dances. As BDS 1.26.70.

const (
	// MusicReach is how far from the music an allay dances, in blocks.
	MusicReach = 10
	// noteKept is how many ticks an allay keeps to the note block it heard when another one plays.
	noteKept = 600
	// doubleEvery is how many ticks an allay and its double wait before either doubles again.
	doubleEvery = 6000
	// allayHealEvery is how many ticks apart an allay heals by one health.
	allayHealEvery = 10
)

// allay is what an allay remembers.
type allay struct {
	// note is the note block it heard last, on tick noteTick.
	note     behavior.Pos
	noteTick uint64
	hasNote  bool
	// music is where the music it dances to plays.
	music behavior.Vec3
	// doubles is the tick from which it doubles again.
	doubles uint64
}

// AllayHooks is what an engine with players' achievements implements on its Hooks.
type AllayHooks interface {
	// AwardOwner gives the mob's owner an achievement. Runs: Apply.
	AwardOwner(m *Mob, achievement int32)
}

// HearsNotes reports that the engine listens for note blocks for the mob (HeardNote).
func (m *Mob) HearsNotes() bool { return m.class.allay }

// HeardNote is the sound of a note block reaching the mob on a tick: another one than the last it
// follows only once that was long ago. Runs: the mob's region.
func (m *Mob) HeardNote(p behavior.Pos, now uint64) {
	if a := &m.allay; !a.hasNote || a.note == p || now > a.noteTick+noteKept {
		a.note, a.noteTick, a.hasNote = p, now, true
	}
}

// HeardNoteblock implements behavior.NoteblockListener.
func (m *Mob) HeardNoteblock() (p behavior.Pos, tick uint64, ok bool) {
	return m.allay.note, m.allay.noteTick, m.allay.hasNote
}

// ForgetNoteblock implements behavior.NoteblockListener.
func (m *Mob) ForgetNoteblock() { m.allay.hasNote = false }

// HeardMusic is music starting or ending at p: within MusicReach the mob dances to it, or stops.
// Runs: the mob's region.
func (m *Mob) HeardMusic(p behavior.Vec3, on bool) {
	if !m.class.allay || m.Dead() || !m.near(p, MusicReach) {
		return
	}
	if on {
		m.allay.music = p
	}
	m.SetFlag(protocol.EntityDataFlagDancing, on)
}

// allayTick heals the allay and stops the dance of one that has got too far from the music.
func (m *Mob) allayTick() {
	if m.ticks%allayHealEvery == 0 && !m.Dead() {
		m.hp.SetValue(min(m.hp.Value()+1, m.hp.Max()))
	}
	if m.Flag(protocol.EntityDataFlagDancing) && !m.near(m.allay.music, MusicReach) {
		m.SetFlag(protocol.EntityDataFlagDancing, false)
	}
}

// near reports that the mob is within reach of p.
func (m *Mob) near(p behavior.Vec3, reach float32) bool {
	d := behavior.Vec3{X: p.X - m.body.Pos.X, Y: p.Y - m.body.Pos.Y, Z: p.Z - m.body.Pos.Z}
	return d.X*d.X+d.Y*d.Y+d.Z*d.Z <= reach*reach
}

// Doubles reports that a player's item makes the mob double: a shard, while it dances and long enough
// after the last time.
func (m *Mob) Doubles(item string, now uint64) bool {
	return m.class.allay && item == itemname.AmethystShard && m.Flag(protocol.EntityDataFlagDancing) && now >= m.allay.doubles
}

// Double makes another mob like this one where it is. Runs: the mob's region.
func (m *Mob) Double(now uint64) {
	h, ok := m.hooks.(SpawnHooks)
	if !ok {
		return
	}
	m.hooks.ActorEvent(m, packet.ActorEventLoveHearts, 0)
	m.playSoundNamed(packet.SoundEventAmethystBlockChime, m.Eyes())
	m.allay.doubles = now + doubleEvery
	if c := h.SpawnEntity(m, m.typ, "", SpawnSummoned); c != nil {
		c.allay.doubles = m.allay.doubles
	}
}

// Carries implements behavior.ItemGiver.
func (m *Mob) Carries() behavior.Container {
	if m.items.Inventory == nil {
		return nil
	}
	return m.items.Inventory
}

// HandOver implements behavior.ItemGiver: the item leaves from the mob's eyes, and a cake for a note
// block earns its owner an achievement.
func (m *Mob) HandOver(it behavior.Item, v behavior.Vec3, toNoteblock bool) bool {
	if it.Empty() {
		return false
	}
	m.do(op{kind: opThrowItem, n: handedDelay, item: it, at: m.Eyes(), dir: v})
	if toNoteblock && it.Name == blockname.Cake {
		m.do(op{kind: opAwardOwner, n: protocol.AchievementBirthdaySong})
	}
	return true
}

var (
	_ behavior.NoteblockGiver = (*Mob)(nil)
	_ behavior.ItemGiver      = (*Mob)(nil)
)
