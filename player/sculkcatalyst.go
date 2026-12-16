package player

import (
	"maps"
	"math/rand/v2"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"

	"github.com/helix-bedrock/helix-data/statename"
)

// Sculk catalysts as BDS 1.26.70: the block entity hears a mob's death (the entity_die game
// event), the first catalyst to hear it takes the experience the mob would have dropped had a
// player killed it as charge for its spreader (sculkspread.go) and the mob drops no
// experience; the catalyst then blooms for 8 ticks. Not checked against BDS: the hearing
// range (8), player deaths (not taken here), the bloom event's payload types and the saved
// cursor keys.
const (
	// blockEntitySculkCatalyst is the catalyst's block entity ID.
	blockEntitySculkCatalyst = "SculkCatalyst"
	// catalystRange is how far a catalyst hears a death, in blocks.
	catalystRange = 8
	// catalystBloomTicks is how long the bloom state lasts.
	catalystBloomTicks = 8
	// gameEventEntityDie is the entity_die game event's ID.
	gameEventEntityDie int32 = 18
	// The saved spreader's keys: the cursor list and each cursor's fields.
	catalystCursorsTag = "cursors"
	cursorChargeTag    = "charge"
	cursorFacingTag    = "facing"
)

// SculkCatalyst is a sculk catalyst's block entity: its charge spreader. Runs: owner of its
// chunk.
type SculkCatalyst struct {
	s *Host
	// saved is what was loaded that the catalyst does not use, written back as it came.
	saved map[string]any
	// spread holds the live charge cursors.
	spread sculkSpreader
	// lvl is the region the spreader works in this tick, kept here so passing it allocates
	// nothing.
	lvl sculkRegion
	// rnd is the catalyst's random for its cursors.
	rnd *rand.Rand
	// chunk is the chunk it is in, marked changed while cursors run.
	chunk world.ChunkHandle
}

// newSculkCatalyst makes a catalyst's block entity with no cursors.
func (s *Host) newSculkCatalyst() *SculkCatalyst {
	return &SculkCatalyst{s: s, rnd: rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))} //nolint:gosec // gameplay randomness
}

// GameEventRange is how far the catalyst hears.
func (e *SculkCatalyst) GameEventRange() int32 { return catalystRange }

// HearGameEvent takes a mob's death that no catalyst took yet.
func (e *SculkCatalyst) HearGameEvent(r *world.Region, pos cube.Pos, ev world.GameEvent) {
	if ev.ID != gameEventEntityDie {
		return
	}
	m, ok := ev.Source.(*Mob)
	if !ok || m.sculkTaken || m.m == nil {
		return
	}
	e.take(r, pos, m.m.DeathExperienceAsPlayerKill(), m.sculkDeathPos())
	m.sculkTaken = true
}

// take is a death taken with xp the mob would drop, at the block its cursors start on: the
// charge goes to the spreader when there is any, and the catalyst blooms either way.
func (e *SculkCatalyst) take(r *world.Region, pos cube.Pos, xp int32, at cube.Pos) {
	if xp > 0 {
		e.spread.addCursors(at, xp)
		e.chunk.Changed()
	}
	e.s.bloomCatalyst(r, pos)
}

// postDeathEvent posts the mob's entity_die game event at its position, which sculk
// catalysts take and sensors hear.
func (m *Mob) postDeathEvent(r *world.Region) {
	r.PostGameEvent(world.GameEvent{ID: gameEventEntityDie, Pos: mglVec(m.m.Pos()), Source: m})
}

// sculkDeathPos is the block a dead mob's cursors start on: the lower of the block above the
// one it stands on and the block at its body.
func (m *Mob) sculkDeathPos() cube.Pos {
	on := standingOn(mglVec(m.m.Pos())).Side(cube.FaceUp)
	body := world.BlockAt(mglVec(m.m.AttachPos(int(AttachBody))))
	if body[1] < on[1] {
		return body
	}
	return on
}

// bloomCatalyst sets the catalyst at pos blooming, with its tick 8 ticks on to end it, the
// bloom event and sound.
func (s *Host) bloomCatalyst(r *world.Region, pos cube.Pos) {
	b, ok := r.Block(pos, 0)
	if !ok {
		return
	}
	on := s.withState(b, statename.Bloom, uint8(1))
	if r.SetBlock(pos, 0, on) {
		r.UpdateNeighbours(pos)
	}
	r.ScheduleTick(pos, on, catalystBloomTicks, 0)
	tags := map[string]any{"originX": int32(pos[0]), "originY": int32(pos[1]), "originZ": int32(pos[2])} //nolint:gosec // block coordinates fit int32
	if pk := levelEventGeneric(packet.LevelEventSculkCatalystBloom, tags); pk != nil {
		r.Broadcast(pos, pk, nil)
	}
	playSound(r, pos, s.blockSound(packet.SoundEventSculkCatalystBloom, blockCenter(pos), on), nil)
}

// CatalystTick is the catalyst's queued tick: its bloom ends. Runs: owner of the region.
func (s *Host) CatalystTick(r *world.Region, pos cube.Pos, block uint32) {
	if v, _ := s.reg.Blocks.States(block)[statename.Bloom].(uint8); v == 0 {
		return
	}
	if r.SetBlock(pos, 0, s.withState(block, statename.Bloom, uint8(0))) {
		r.UpdateNeighbours(pos)
	}
}

// TickBlockEntity runs the spreader's tick.
func (e *SculkCatalyst) TickBlockEntity(r *world.Region, pos cube.Pos) {
	if len(e.spread.cursors) == 0 || e.s.sculk == nil {
		return
	}
	e.lvl = sculkRegion{s: e.s, r: r}
	e.spread.update(&e.lvl, e.s.sculk, pos, e.rnd)
	e.lvl.r = nil
	e.chunk.Changed()
}

// BindBlockEntity keeps the chunk the catalyst is in.
func (e *SculkCatalyst) BindBlockEntity(h world.ChunkHandle) { e.chunk = h }

// SaveData is what is saved of a catalyst: its cursors' blocks, charges and faces.
func (e *SculkCatalyst) SaveData(pos cube.Pos) map[string]any {
	m := maps.Clone(e.saved)
	if m == nil {
		m = map[string]any{nbtkey.IsMovable: uint8(1)}
	}
	m[nbtkey.ID] = blockEntitySculkCatalyst
	m[nbtkey.X], m[nbtkey.Y], m[nbtkey.Z] = int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
	cursors := make([]any, 0, len(e.spread.cursors))
	for _, c := range e.spread.cursors {
		cursors = append(cursors, map[string]any{
			nbtkey.X: int32(c.pos[0]), nbtkey.Y: int32(c.pos[1]), nbtkey.Z: int32(c.pos[2]), //nolint:gosec // block coordinates fit int32
			cursorChargeTag: int16(c.charge), cursorFacingTag: int16(c.faces), //nolint:gosec // charge is at most 1000, faces -2 to 63
		})
	}
	m[catalystCursorsTag] = cursors
	return m
}

// NetworkData is the same.
func (e *SculkCatalyst) NetworkData(pos cube.Pos) map[string]any { return e.SaveData(pos) }

// loadSculkCatalyst brings back a saved catalyst and its cursors (each waiting 0 ticks with
// decay delay 1, as those are not saved).
func (s *Host) loadSculkCatalyst(saved map[string]any) *SculkCatalyst {
	e := s.newSculkCatalyst()
	e.saved = maps.Clone(saved)
	delete(e.saved, catalystCursorsTag)
	var list []map[string]any
	switch v := saved[catalystCursorsTag].(type) {
	case []any:
		for _, c := range v {
			if m, ok := c.(map[string]any); ok {
				list = append(list, m)
			}
		}
	case []map[string]any:
		list = v
	}
	for _, c := range list {
		if len(e.spread.cursors) >= sculkMaxCursors {
			break
		}
		x, _ := c[nbtkey.X].(int32)
		y, _ := c[nbtkey.Y].(int32)
		z, _ := c[nbtkey.Z].(int32)
		charge, _ := c[cursorChargeTag].(int16)
		faces, ok := c[cursorFacingTag].(int16)
		if !ok {
			faces = int16(cursorFacesNone)
		}
		if charge <= 0 {
			continue
		}
		e.spread.cursors = append(e.spread.cursors, sculkCursor{
			pos: cube.Pos{int(x), int(y), int(z)}, charge: min(int32(charge), sculkMaxCharge), decay: 1, faces: int32(faces),
		})
	}
	return e
}
