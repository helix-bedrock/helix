package player

import (
	"maps"
	"math"
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/helix/game/particle"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// Creaking hearts as BDS 1.26.60 runs them. The research note is private.
//
// A heart with a pale oak log on both ends of its axis (or with a creaking out) is dormant by
// day and awake by night; any other is uprooted and does nothing. An awake heart with a player
// near it spawns one creaking, whose home is the heart. The creaking tells its heart when a
// player hits it (a trail of particles, and resin on the logs around) and when it crumbles;
// the heart crumbles a creaking that is too far or out by day.
const (

	// heartCreakingTag is the saved unique ID of the creaking it spawned, -1 for none.
	heartCreakingTag = "SpawnedCreakingID"

	eventHeartSpawned      = "minecraft:entity_spawned_by_creaking_heart"
	eventCreakingCrumble   = "minecraft:crumble"
	eventCreakingCrumbling = "minecraft:on_spawned_creaking_crumbling"
	eventCreakingDamaged   = "minecraft:on_spawned_creaking_damaged_by_player"

	// heartNightStart and heartNightEnd are the day times a heart is awake between.
	heartNightStart, heartNightEnd = 12601, 23401
	// heartCooldown and heartCooldownSpread are the ticks between two looks at its creaking.
	heartCooldown, heartCooldownSpread = 20, 5
	// heartMissingLooks is how many looks in a row must miss the creaking before the heart
	// forgets it.
	heartMissingLooks = 5
	// heartCrumbledCooldown is the cooldown a crumbling creaking leaves.
	heartCrumbledCooldown = 2
	// heartTrail is the ticks a trail lasts; it shows particles above heartTrailParticles
	// and sounds every heartTrailSound ticks.
	heartTrail, heartTrailParticles, heartTrailSound = 100, 51, 10
	// heartKeepDistSq is the squared distance a creaking may be from its heart.
	heartKeepDistSq = 1088
	// heartPlayerRange is how near a player must be for a creaking to spawn, and the reach
	// of the comparator signal.
	heartPlayerRange = 32
	// heartSpawnTries, heartSpawnSpread, heartSpawnUp and heartSpawnDrop place a creaking.
	heartSpawnTries, heartSpawnSpread, heartSpawnUp, heartSpawnDrop = 5, 16, 8, 16
	// heartHitParticles are the particles at the heart when its creaking is hit.
	heartHitParticles = 20
	// heartResinDepth is how many logs from the heart resin may grow on.
	heartResinDepth = 2
	// creakingHeight is the creaking's height; its middle is where trails start.
	creakingHeight = 2.7
	// creakingPuff is the spawn puff's size for a creaking, 0.9 wide and 2.7 high.
	creakingPuff = 1 + 3<<8
	// particleCreakingCrumble is the particle type the creaking's crumble event names.
	particleCreakingCrumble = "creakingcrumble"
)

// paleOakLogs are the blocks a heart needs on its ends and grows resin on.
var paleOakLogs = map[string]bool{
	blockname.PaleOakLog: true, blockname.StrippedPaleOakLog: true,
	blockname.PaleOakWood: true, blockname.StrippedPaleOakWood: true,
}

// CreakingHeart is a creaking heart's block entity.
type CreakingHeart struct {
	s     *Host
	saved map[string]any
	// creaking is the unique ID of its creaking, -1 for none.
	creaking int64
	// cooldown counts down to the next look at the creaking; trail is the ticks its trail
	// still lasts.
	cooldown, trail int32
	// missing counts the looks in a row that did not find its creaking.
	missing int
}

func (s *Host) newCreakingHeart() *CreakingHeart { return &CreakingHeart{s: s, creaking: -1} }

// loadCreakingHeart brings back a saved heart.
func (s *Host) loadCreakingHeart(saved map[string]any) *CreakingHeart {
	h := &CreakingHeart{s: s, saved: maps.Clone(saved), creaking: -1}
	if id, ok := saved[heartCreakingTag].(int64); ok {
		h.creaking = id
	}
	delete(h.saved, heartCreakingTag)
	return h
}

// KeepBlockEntity keeps the heart, and with it its creaking, through its changes of state.
func (h *CreakingHeart) KeepBlockEntity(block uint32) bool {
	return h.s.reg.Blocks.Name(block) == blockname.CreakingHeart
}

// SaveData is the heart as saved: its creaking.
func (h *CreakingHeart) SaveData(pos cube.Pos) map[string]any {
	m := maps.Clone(h.saved)
	if m == nil {
		m = map[string]any{nbtkey.IsMovable: uint8(1)}
	}
	m[nbtkey.ID] = nbtkey.BlockEntityCreakingHeart
	m[nbtkey.X], m[nbtkey.Y], m[nbtkey.Z] = int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
	m[heartCreakingTag] = h.creaking
	return m
}

// NetworkData is what is saved.
func (h *CreakingHeart) NetworkData(pos cube.Pos) map[string]any { return h.SaveData(pos) }

// night reports the heart's dimension has a day cycle and it is night there.
func (h *CreakingHeart) night(r *world.Region) bool {
	if r.Dimension().ID() != mcdb.Overworld {
		return false
	}
	t := h.s.DayTime() % 24000
	return t >= heartNightStart && t < heartNightEnd
}

// rooted reports a pale oak log along the heart's axis on both of its ends.
func (h *CreakingHeart) rooted(r *world.Region, pos cube.Pos, block uint32) bool {
	blocks := h.s.reg.Blocks
	axis, _ := blocks.States(block)[statename.PillarAxis].(string)
	a, b := cube.FaceDown, cube.FaceUp
	switch axis {
	case "x":
		a, b = cube.FaceWest, cube.FaceEast
	case "z":
		a, b = cube.FaceNorth, cube.FaceSouth
	}
	for _, f := range [2]cube.Face{a, b} {
		n, ok := r.Block(pos.Side(f), 0)
		if !ok || !paleOakLogs[blocks.Name(n)] {
			return false
		}
		if na, _ := blocks.States(n)[statename.PillarAxis].(string); na != axis {
			return false
		}
	}
	return true
}

// update sets the heart's state to what its logs, creaking and the time make it, and returns
// the state.
func (h *CreakingHeart) update(r *world.Region, pos cube.Pos, block uint32) string {
	state, _ := h.s.reg.Blocks.States(block)[statename.CreakingHeartState].(string)
	want := statename.ValueUprooted
	if h.creaking != -1 || h.rooted(r, pos, block) {
		want = statename.ValueDormant
		if h.night(r) {
			want = statename.ValueAwake
		}
	}
	if want != state {
		if next := h.s.withState(block, statename.CreakingHeartState, want); next != block {
			r.SetBlock(pos, 0, next)
			r.UpdateNeighbours(pos)
		}
	}
	return want
}

// mob is the heart's creaking, nil when it has none in the region.
func (h *CreakingHeart) mob(r *world.Region) *Mob {
	if h.creaking == -1 {
		return nil
	}
	o, ok := h.s.entityByID(r, behavior.ID(h.creaking)).(*Mob)
	if !ok || o.gone {
		return nil
	}
	return o
}

// TickBlockEntity is BDS's tick: the state, the trail, then every second or so its creaking.
func (h *CreakingHeart) TickBlockEntity(r *world.Region, pos cube.Pos) {
	block, ok := r.Block(pos, 0)
	if !ok || h.s.reg.Blocks.Name(block) != blockname.CreakingHeart {
		return
	}
	state := h.update(r, pos, block)
	if state == statename.ValueUprooted {
		return
	}
	if h.trail != 0 {
		if o := h.mob(r); o == nil {
			h.trail = 0
		} else {
			h.tickTrail(r, pos, o)
		}
	}
	if h.cooldown >= heartCrumbledCooldown {
		h.cooldown--
		return
	}
	h.cooldown = heartCooldown + rand.Int32N(heartCooldownSpread) //nolint:gosec // gameplay randomness
	if o := h.mob(r); o != nil {
		h.missing = 0
		if h.night(r) && heartDistSq(pos, o) <= heartKeepDistSq {
			return
		}
		o.m.RunEvent(eventCreakingCrumble)
	} else if h.creaking != -1 {
		// A creaking not found may only not be loaded yet: its chunk comes back a moment
		// after the heart's when a player returns. It is given a few looks before it is
		// forgotten, or the heart would spawn a second one beside it.
		if h.missing++; h.missing < heartMissingLooks {
			return
		}
	}
	h.missing = 0
	if h.creaking != -1 {
		h.creaking = -1
		r.SaveBlockEntity(pos)
		return
	}
	if state == statename.ValueAwake {
		h.spawn(r, pos)
	}
}

// heartDistSq is the squared distance from the heart's bottom middle to the creaking's feet.
func heartDistSq(pos cube.Pos, o *Mob) float32 {
	return o.Position().Sub(blockVec(pos).Add(mgl32.Vec3{0.5, 0, 0.5})).LenSqr()
}

// tickTrail is one tick of the trail between a hit creaking and the heart.
func (h *CreakingHeart) tickTrail(r *world.Region, pos cube.Pos, o *Mob) {
	body := o.Position().Add(mgl32.Vec3{0, creakingHeight / 2, 0})
	if h.trail >= heartTrailParticles {
		h.particles(r, pos, body, 1, 1)
	}
	if h.trail%heartTrailSound == 0 {
		f := float32(heartTrail-h.trail)*0.8/heartTrail + 0.2
		at := body.Add(blockCenter(pos).Sub(body).Mul(f))
		playSound(r, world.BlockAt(at), soundEvent{
			name: packet.SoundEventBlockCreakingHeartTrail, pos: at, extra: int32((f - 0.5) * 2 * 1000),
		}, nil)
	}
	h.trail--
}

// The fields of the trail between a creaking and its heart: where both are and how many particles each has.
const (
	heartKeyCreakingX      = "CreakingX"
	heartKeyCreakingY      = "CreakingY"
	heartKeyCreakingZ      = "CreakingZ"
	heartKeyHeartX         = "HeartX"
	heartKeyHeartY         = "HeartY"
	heartKeyHeartZ         = "HeartZ"
	heartKeyCreakingAmount = "CreakingAmount"
	heartKeyHeartAmount    = "HeartAmount"
)

// particles shows the trail's particles: some at the creaking and some at the heart.
func (h *CreakingHeart) particles(r *world.Region, pos cube.Pos, body mgl32.Vec3, atCreaking, atHeart int32) {
	pk := levelEventGeneric(packet.LevelEventParticleCreakingHeartTrail, map[string]any{
		heartKeyCreakingX: body[0], heartKeyCreakingY: body[1], heartKeyCreakingZ: body[2],
		heartKeyHeartX: float32(pos[0]), heartKeyHeartY: float32(pos[1]), heartKeyHeartZ: float32(pos[2]),
		heartKeyCreakingAmount: atCreaking, heartKeyHeartAmount: atHeart,
	})
	if pk != nil {
		r.Broadcast(pos, pk, nil)
	}
}

// spawn puts a creaking near the heart when mobs may spawn and a player is near.
func (h *CreakingHeart) spawn(r *world.Region, pos cube.Pos) {
	s := h.s
	if !s.rules().DoMobSpawning {
		return
	}
	if h.playerNear(r, pos) {
		h.spawnCreaking(r, pos)
	}
}

// spawnCreaking tries a few spots around the heart for its creaking.
func (h *CreakingHeart) spawnCreaking(r *world.Region, pos cube.Pos) {
	s := h.s
	for range heartSpawnTries {
		x := pos[0] + rand.IntN(2*heartSpawnSpread+1) - heartSpawnSpread //nolint:gosec // gameplay randomness
		z := pos[2] + rand.IntN(2*heartSpawnSpread+1) - heartSpawnSpread //nolint:gosec // gameplay randomness
		at, ok := h.surface(r, cube.Pos{x, pos[1] + heartSpawnUp, z})
		if !ok {
			continue
		}
		feet := blockVec(at).Add(mgl32.Vec3{0.5, 0, 0.5})
		o, ok := s.newMob(entityname.Creaking, feet, 0, definition.InitEvent, eventHeartSpawned)
		if !ok {
			return
		}
		home := behavior.Pos{X: int32(pos[0]), Y: int32(pos[1]), Z: int32(pos[2])} //nolint:gosec // block coordinates fit int32
		o.m.SetHomeAt(home, int(s.dimensionID(r.Dimension())))
		o.add(r)
		h.creaking = int64(o.m.ID())
		// BDS's puff where a block spawned a mob, sized by the mob: its width, and its height
		// in the next byte, both rounded up.
		levelEvent(r, at, blockVec(at), packet.LevelEventParticlesMobBlockSpawn, creakingPuff)
		// The creaking's own spawn sound, and the heart's.
		playSound(r, at, soundEvent{name: packet.SoundEventCreakingHeartSpawn, pos: feet, extra: -1}.by(entityname.Creaking), nil)
		if hb, ok := r.Block(pos, 0); ok {
			playSound(r, pos, s.blockSound(packet.SoundEventCreakingHeartSpawn, blockCenter(pos), hb), nil)
		}
		r.SaveBlockEntity(pos)
		return
	}
}

// playerNear reports a player within the heart's range.
func (h *CreakingHeart) playerNear(r *world.Region, pos cube.Pos) bool {
	sc := h.s.scratch()
	defer sc.done()
	sc.list = r.AppendPlayers(sc.list)
	c := blockCenter(pos)
	for _, e := range sc.list {
		if e.Position().Sub(c).LenSqr() <= heartPlayerRange*heartPlayerRange {
			return true
		}
	}
	return false
}

// surface is the first spot at or under top, within the drop, with solid ground that is not
// leaves under it and room for a creaking over it.
func (h *CreakingHeart) surface(r *world.Region, top cube.Pos) (cube.Pos, bool) {
	s := h.s
	free := func(p cube.Pos) bool {
		b, ok := r.Block(p, 0)
		if !ok || s.reg.Blocks.Properties(b).SolidMaterial {
			return false
		}
		// Grass and flowers do not stop a creaking; water and lava do.
		m, _ := liquidAt(s.reg, r, p)
		return m == 0
	}
	for i := range heartSpawnDrop {
		p := cube.Pos{top[0], top[1] - i, top[2]}
		below, ok := r.Block(p.Side(cube.FaceDown), 0)
		if !ok {
			return cube.Pos{}, false
		}
		if !s.reg.Blocks.Properties(below).SolidMaterial || blockfamily.Leaves.Has(s.reg.Blocks.Name(below)) {
			continue
		}
		if free(p) && free(p.Side(cube.FaceUp)) && free(p.Add(cube.Pos{0, 2, 0})) {
			return p, true
		}
	}
	return cube.Pos{}, false
}

// creakingEvent runs an event a creaking sent its home block: one crumbling shortens the wait
// for the next, one a player hit starts a trail and grows resin.
func (s *Host) creakingEvent(r *world.Region, pos cube.Pos, event string, by *mob.Mob) {
	be, _ := r.BlockEntity(pos)
	h, ok := be.(*CreakingHeart)
	block, loaded := r.Block(pos, 0)
	if !ok || !loaded || s.reg.Blocks.Name(block) != blockname.CreakingHeart {
		return
	}
	state, _ := s.reg.Blocks.States(block)[statename.CreakingHeartState].(string)
	if state == statename.ValueUprooted {
		return
	}
	if event == eventCreakingCrumbling {
		h.cooldown = heartCrumbledCooldown
		return
	}
	if h.trail != 0 {
		return
	}
	h.trail = heartTrail
	body := mglVec(by.Pos()).Add(mgl32.Vec3{0, creakingHeight / 2, 0})
	h.particles(r, pos, body, 0, heartHitParticles)
	if state == statename.ValueAwake {
		h.growResin(r, pos)
	}
}

// growResin puts two or three resin clumps on the pale oak logs within two logs of the
// heart, on free sides picked at random.
func (h *CreakingHeart) growResin(r *world.Region, pos cube.Pos) {
	s := h.s
	left := 2 + rand.IntN(2) //nolint:gosec // gameplay randomness
	type log struct {
		pos   cube.Pos
		depth int
	}
	seen := map[cube.Pos]bool{pos: true}
	queue := []log{{pos: pos}}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, i := range rand.Perm(6) { //nolint:gosec // gameplay randomness
			face := cube.Face(i) //nolint:gosec // 0 to 5
			n := cur.pos.Side(face)
			b, ok := r.Block(n, 0)
			if !ok || seen[n] {
				continue
			}
			if paleOakLogs[s.reg.Blocks.Name(b)] {
				seen[n] = true
				if cur.depth < heartResinDepth {
					queue = append(queue, log{pos: n, depth: cur.depth + 1})
				}
				continue
			}
			// Resin clings to logs only, never to the heart itself.
			if cur.depth == 0 || !s.placeResin(r, n, b, face.Opposite()) {
				continue
			}
			if left--; left == 0 {
				return
			}
		}
	}
}

// placeResin puts a resin clump at pos clinging to the given side, or adds the side to the
// clump there. It reports whether it did.
func (s *Host) placeResin(r *world.Region, pos cube.Pos, block uint32, side cube.Face) bool {
	bit := direction.MultiFaceBit(side)
	var next uint32
	switch {
	case block == s.reg.Blocks.Air():
		id, ok := s.reg.Blocks.StateID(blockname.ResinClump, map[string]any{statename.MultiFaceDirectionBits: bit})
		if !ok {
			return false
		}
		next = id
	case s.reg.Blocks.Name(block) == blockname.ResinClump:
		bits, _ := s.reg.Blocks.States(block)[statename.MultiFaceDirectionBits].(int32)
		if bits&bit != 0 {
			return false
		}
		if next = s.withState(block, statename.MultiFaceDirectionBits, bits|bit); next == block {
			return false
		}
	default:
		return false
	}
	r.SetBlock(pos, 0, next)
	r.UpdateNeighbours(pos)
	playSound(r, pos, s.blockSound(packet.SoundEventPlace, blockCenter(pos), next), nil)
	s.postBlockGameEvent(r, gameevent.BlockPlace, pos, nil, next, true)
	return true
}

// ComparatorSignal is how near the heart's creaking is: 15 beside it down to 0 at 32 blocks.
func (h *CreakingHeart) ComparatorSignal(r *world.Region, pos cube.Pos) int32 {
	block, ok := r.Block(pos, 0)
	if !ok {
		return 0
	}
	if state, _ := h.s.reg.Blocks.States(block)[statename.CreakingHeartState].(string); state == statename.ValueUprooted {
		return 0
	}
	o := h.mob(r)
	if o == nil {
		return 0
	}
	d := float32(math.Sqrt(float64(heartDistSq(pos, o))))
	if d > heartPlayerRange {
		return 0
	}
	return 15 - int32(d/heartPlayerRange*15)
}

// ParticleType implements mob.ParticleTypeEnv: one of BDS's particle types by name at p, as
// the level event the client turns into the particle.
func (s *Host) ParticleType(r *world.Region, name string, p behavior.Vec3) {
	pos := mglVec(p)
	if name == particleCreakingCrumble {
		// The client draws nothing for this type's level event: its two particle effects
		// (bark, and the glowing bits) are sent themselves, both from the creaking's middle.
		r.SpawnParticle(particle.CreakingCrumbleBody, pos)
		r.SpawnParticle(particle.CreakingCrumbleHead, pos)
		return
	}
	id, ok := particle.TypeID(name)
	if !ok {
		return
	}
	levelEvent(r, world.BlockAt(pos), pos, packet.LevelEventParticleLegacyEvent|id, 0)
}
