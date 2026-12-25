package player

import (
	"maps"
	"math"
	"math/rand/v2"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/actor/mob/golem"
	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// Beehives and bee nests, matching BDS 1.26.60: the block entity (bees inside, their tick,
// letting them out, load and save), the block's answer to a bee's
// minecraft:bee_returned_to_hive, nectar turning into honey, and evicting every bee when the
// hive is disturbed or burns. Harvesting and breaking are block_beehive_use.go's.

// BDS's names and numbers for a hive.
const (
	// hiveMaxBees is how many bees fit in one hive.
	hiveMaxBees = 3
	// hiveStayNectar and hiveStay are how long a bee stays in, with and without nectar.
	hiveStayNectar = 2400
	hiveStay       = 600
	// hiveSpawnStay is how long the bees a new nest starts with stay in.
	hiveSpawnStay = 100
	// hiveWorkOdds and hiveWorkBelow: the work sound plays when a roll of 1000 is at most 4.
	hiveWorkOdds  = 1000
	hiveWorkBelow = 4
	// hiveExitOdds is the 1 in n chance each tick a bee ready to leave does.
	hiveExitOdds = 20
	// hiveRainStay is the rain level above which bees stay in.
	hiveRainStay = 0.2
	// hiveDarkStay is the sky darkening at which bees stay in for the night.
	hiveDarkStay = 4
	// hiveHoneyMax is a full hive's honey_level.
	hiveHoneyMax = 5
	// hiveHoneyBonusOdds is the 1 in n chance a delivery adds a second level.
	hiveHoneyBonusOdds = 100
	// The saved fields.
	hiveOccupantsTag = "Occupants"
	hiveSpawnTag     = "ShouldSpawnBees"
	hiveIDTag        = "ActorIdentifier"
	hiveDataTag      = "SaveData"
	hiveTicksTag     = "TicksLeftToStay"
	// The events.
	eventBeeReturned     = "minecraft:bee_returned_to_hive"
	eventHiveFull        = "minecraft:hive_full"
	eventExitedHive      = "minecraft:exited_hive"
	eventExitedDisturbed = "minecraft:exited_disturbed_hive"
	eventExitedOnFire    = "minecraft:exited_hive_on_fire"
	// propertyHasNectar is the bee's nectar property.
	propertyHasNectar = "minecraft:has_nectar"
)

// The faces, numbered as BDS numbers them.
const (
	faceDown = iota
	faceUp
	faceNorth
	faceSouth
	faceWest
	faceEast
)

// faceOffsets are the faces' directions, by number.
var faceOffsets = [...]cube.Pos{faceDown: {0, -1, 0}, faceUp: {0, 1, 0}, faceNorth: {0, 0, -1}, faceSouth: {0, 0, 1}, faceWest: {-1, 0, 0}, faceEast: {1, 0, 0}}

// hiveExitFaces is the face a bee leaves by for the hive's direction state.
var hiveExitFaces = [...]int{faceSouth, faceWest, faceNorth, faceEast}

// hiveEvictFaces are the faces tried when every bee is thrown out, in BDS's order.
var hiveEvictFaces = [...]int{faceNorth, faceEast, faceSouth, faceWest, faceUp, faceDown}

// isHiveName reports a beehive or bee nest.
func isHiveName(name string) bool { return name == blockname.Beehive || name == blockname.BeeNest }

// hiveOccupant is one bee inside a hive: its type, its saved actor (empty for a bee the nest
// made) and how long it stays.
type hiveOccupant struct {
	id    string
	data  map[string]any
	ticks int32
}

// Beehive is a beehive's or bee nest's block entity: the bees inside. Get it with
// [BeehiveAt]. Runs: owner of its chunk.
type Beehive struct {
	s     *Host
	saved map[string]any
	bees  []hiveOccupant
	// spawnBees adds two or three bees on the next tick. A new hive starts with it set, as
	// BDS's does; a player placing one clears it, so only generated and grown nests fill.
	spawnBees bool
	chunk     world.ChunkHandle
}

// BeehiveAt returns the hive block entity at pos. Runs: owner of the chunk.
func BeehiveAt(r *world.Region, pos cube.Pos) (*Beehive, bool) {
	be, ok := r.BlockEntity(pos)
	if !ok {
		return nil, false
	}
	h, ok := be.(*Beehive)
	return h, ok
}

// GeneratedBlockEntity marks the hive as one generated nests get when their chunk joins.
func (h *Beehive) GeneratedBlockEntity() {}

// Bees is how many bees are inside.
func (h *Beehive) Bees() int { return len(h.bees) }

// SetSpawnBees makes the hive add two or three bees on its next tick, as a generated nest.
func (h *Beehive) SetSpawnBees(on bool) {
	h.spawnBees = on
	h.changed()
}

// BindBlockEntity keeps the chunk the hive is in.
func (h *Beehive) BindBlockEntity(c world.ChunkHandle) { h.chunk = c }

func (h *Beehive) changed() { h.chunk.Changed() }

// loadBeehive brings back a saved hive as BDS's load does.
func (s *Host) loadBeehive(saved map[string]any) *Beehive {
	h := &Beehive{s: s, saved: maps.Clone(saved)}
	delete(h.saved, hiveOccupantsTag)
	if v, _ := saved[hiveSpawnTag].(uint8); v != 0 {
		h.spawnBees = true
	}
	list, _ := saved[hiveOccupantsTag].([]any)
	h.addOccupants(list)
	return h
}

// addOccupants adds the bees of a saved Occupants list.
func (h *Beehive) addOccupants(list []any) {
	for _, e := range list {
		m, ok := e.(map[string]any)
		if !ok {
			continue
		}
		id, _ := m[hiveIDTag].(string)
		data, _ := m[hiveDataTag].(map[string]any)
		ticks, _ := m[hiveTicksTag].(int32)
		h.bees = append(h.bees, hiveOccupant{id: id, data: data, ticks: ticks})
	}
}

// occupantList is the bees as BDS saves them: Occupants.
func (h *Beehive) occupantList() []any {
	list := make([]any, 0, len(h.bees))
	for _, b := range h.bees {
		data := b.data
		if data == nil {
			data = map[string]any{}
		}
		list = append(list, map[string]any{hiveIDTag: b.id, hiveDataTag: data, hiveTicksTag: b.ticks})
	}
	return list
}

// SaveData is what BDS saves of a hive: its bees and whether it still has to make them.
func (h *Beehive) SaveData(pos cube.Pos) map[string]any {
	m := maps.Clone(h.saved)
	if m == nil {
		m = map[string]any{nbtkey.IsMovable: uint8(1)}
	}
	m[nbtkey.ID] = nbtkey.BlockEntityBeehive
	m[nbtkey.X], m[nbtkey.Y], m[nbtkey.Z] = int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
	m[hiveSpawnTag] = nbtnum.Bool(h.spawnBees)
	m[hiveOccupantsTag] = h.occupantList()
	return m
}

// NetworkData is the same as SaveData.
func (h *Beehive) NetworkData(pos cube.Pos) map[string]any { return h.SaveData(pos) }

// TickBlockEntity is BDS's hive tick: a new nest makes its bees, a hive with bees now and
// then hums, and each bee ready to go comes out.
func (h *Beehive) TickBlockEntity(r *world.Region, pos cube.Pos) {
	if h.spawnBees {
		// BDS also checks a level setting here that was not identified.
		if h.s.rules().DoMobSpawning {
			for range rand.IntN(2) + 2 { //nolint:gosec // gameplay randomness
				h.bees = append(h.bees, hiveOccupant{id: entityname.Bee, ticks: hiveSpawnStay})
			}
		}
		h.spawnBees = false
		h.changed()
	}
	if len(h.bees) == 0 {
		return
	}
	if rand.IntN(hiveWorkOdds) <= hiveWorkBelow { //nolint:gosec // a sound's timing
		playSound(r, pos, soundEvent{name: packet.SoundEventBeehiveWork, pos: blockCenter(pos), extra: -1}, nil)
	}
	kept := h.bees[:0]
	for i := range h.bees {
		if !h.tickOccupant(r, pos, &h.bees[i]) {
			kept = append(kept, h.bees[i])
		}
	}
	clear(h.bees[len(kept):])
	h.bees = kept
	h.changed()
}

// tickOccupant is one bee's tick inside: true when it came out. A bee stays in at night and
// in the rain in a dimension with a sky, until its time is up, and then leaves on a 1 in 20
// roll by the hive's front, if that is air.
func (h *Beehive) tickOccupant(r *world.Region, pos cube.Pos, b *hiveOccupant) bool {
	if b.ticks > 0 {
		b.ticks--
	}
	if r.Dimension() == h.s.overworld && (h.s.SkyDarken(r) >= hiveDarkStay || h.s.Rain(r) > hiveRainStay) {
		return false
	}
	if b.ticks != 0 || rand.IntN(hiveExitOdds) != 0 { //nolint:gosec // gameplay randomness
		return false
	}
	face := faceSouth
	if blk, ok := r.Block(pos, 0); ok {
		if d, isInt := h.s.reg.Blocks.States(blk)[statename.Direction].(int32); isInt && d >= 0 && int(d) < len(hiveExitFaces) {
			face = hiveExitFaces[d]
		}
	}
	front := pos.Add(faceOffsets[face])
	if blk, ok := r.Block(front, 0); !ok || blk != h.s.reg.Blocks.Air() {
		return false
	}
	// Read the nectar from the save: a bee loaded back has no property values until its
	// components are first read, while BDS's loaded actor has them at once.
	nectar := savedNectar(b.data)
	o := h.revive(r, pos, b, face)
	if o == nil {
		return false
	}
	if nectar {
		h.s.deliverNectar(r, pos)
	}
	playSound(r, pos, soundEvent{name: packet.SoundEventBeehiveExit, pos: blockVec(pos), extra: -1}, nil)
	o.m.RunEvent(eventExitedHive)
	return true
}

// hasNectar is BDS's check of a bee carrying nectar: its minecraft:has_nectar property.
func hasNectar(o *Mob) bool {
	v, _ := o.m.BoolProperty(propertyHasNectar)
	return v
}

// savedNectar is hasNectar for a bee still saved in a hive: its saved minecraft:has_nectar
// property. A bee the nest made has no save and no nectar.
func savedNectar(data map[string]any) bool {
	props, _ := data[mobKeyProperties].(map[string]any)
	v, _ := props[propertyHasNectar].(uint8)
	return v != 0
}

// revive brings a bee back out of the hive at pos by the face: its saved self, or a new bee,
// in the middle of the block in front, facing away from the hive, with the hive as its home.
func (h *Beehive) revive(r *world.Region, pos cube.Pos, b *hiveOccupant, face int) *Mob {
	off := faceOffsets[face]
	at := pos.Add(off)
	feet := mgl32.Vec3{float32(at[0]) + 0.5, float32(at[1]) + 0.5, float32(at[2]) + 0.5}
	dx, dy, dz := float64(off[0]), float64(off[1]), float64(off[2])
	yaw := bearing(dx, dz)
	pitch := float32(-degrees(math.Atan2(dy, math.Hypot(dx, dz))))
	typ := actorType(b.id)
	var o *Mob
	if len(b.data) == 0 {
		n, ok := h.s.newMob(typ, feet, yaw, definition.InitSpawned, "")
		if !ok {
			return nil
		}
		o = n
		o.m.SetRotation(yaw, pitch)
	} else {
		data := maps.Clone(b.data)
		data[nbtkey.Pos] = []float32{feet[0], feet[1], feet[2]}
		data[nbtkey.Rotation] = []float32{yaw, pitch}
		data[nbtkey.Motion] = []float32{0, 0, 0}
		// A new ID: a hive item placed twice in creative, a clone and a structure all copy the bees, and two
		// entities with one ID would be saved as one.
		uid := h.s.newUniqueID()
		data[nbtkey.UniqueID] = uid
		n, _, _, ok := h.s.restoreMob(chunk.Entity{ID: uid, Data: data}, typ)
		if !ok {
			return nil
		}
		o = n
	}
	o.m.SetHomeAt(behavior.Pos{X: int32(pos[0]), Y: int32(pos[1]), Z: int32(pos[2])}, int(h.s.dimensionID(r.Dimension()))) //nolint:gosec // block coordinates fit int32
	if !o.spawn(r, SpawnBeehive) {
		return nil
	}
	return o
}

// actorType is the entity type of a saved actor identifier, which may carry an event in <>.
func actorType(id string) string {
	if i := strings.IndexByte(id, '<'); i >= 0 {
		id = id[:i]
	}
	if id == "" {
		return entityname.Bee
	}
	return id
}

// admit is BDS's tryAdmit: a bee with room goes in, saved as it is, to stay 2400 ticks with
// nectar or 600 without. False when the hive is full.
func (h *Beehive) admit(r *world.Region, pos cube.Pos, o *Mob) bool {
	if len(h.bees) >= hiveMaxBees || o.entity == nil {
		return false
	}
	o.m.Unleash(true)
	saved, ok := o.saveEntity(o.entity)
	if !ok {
		return false
	}
	ticks := int32(hiveStay)
	if hasNectar(o) {
		ticks = hiveStayNectar
	}
	h.bees = append(h.bees, hiveOccupant{id: o.m.Type(), data: saved.Data, ticks: ticks})
	playSound(r, pos, soundEvent{name: packet.SoundEventBeehiveEnter, pos: blockVec(pos), extra: -1}, nil)
	h.s.postBlockGameEvent(r, gameevent.BlockChange, pos, nil, 0, false)
	o.s.entityRemoved(o.entity, RemoveEnteredBlock)
	o.remove(o.entity)
	h.changed()
	return true
}

// evictAll throws every bee out, each by a random open face (or a random side when none is
// open): angry ones when the hive was disturbed, else ones fleeing a fire.
func (h *Beehive) evictAll(r *world.Region, pos cube.Pos, angry bool) {
	if len(h.bees) == 0 {
		return
	}
	var open [len(hiveEvictFaces)]int
	n := 0
	air := h.s.reg.Blocks.Air()
	for _, f := range hiveEvictFaces {
		if b, ok := r.Block(pos.Add(faceOffsets[f]), 0); ok && b == air {
			open[n] = f
			n++
		}
	}
	event := eventExitedOnFire
	if angry {
		event = eventExitedDisturbed
	}
	bees := h.bees
	h.bees = nil
	for i := range bees {
		face := rand.IntN(4) + faceNorth //nolint:gosec // gameplay randomness
		if n > 0 {
			face = open[rand.IntN(n)] //nolint:gosec // gameplay randomness
		}
		if o := h.revive(r, pos, &bees[i], face); o != nil {
			o.m.RunEvent(event)
		}
	}
	h.changed()
}

// BlockEvent implements mob.BlockEventEnv: a bee's minecraft:bee_returned_to_hive on a hive
// lets it in, and a full hive sends it minecraft:hive_full.
func (s *Host) BlockEvent(r *world.Region, p behavior.Pos, event string, by *mob.Mob) {
	pos := cube.Pos{int(p.X), int(p.Y), int(p.Z)}
	switch event {
	case eventBeeReturned:
	case eventCreakingCrumbling, eventCreakingDamaged:
		s.creakingEvent(r, pos, event, by)
		return
	case golem.EventSerialize:
		s.serializeGolem(r, pos, by)
		return
	default:
		return
	}
	h, ok := BeehiveAt(r, pos)
	if !ok {
		return
	}
	o, ok := s.entityByID(r, by.ID()).(*Mob)
	if !ok || o.gone {
		return
	}
	if !h.admit(r, pos, o) {
		o.m.RunEvent(eventHiveFull)
	}
}

// deliverNectar is BDS's honey from a bee coming home with nectar: one level, and on a 1 in
// 100 roll one more, up to 5.
func (s *Host) deliverNectar(r *world.Region, pos cube.Pos) {
	b, ok := r.Block(pos, 0)
	if !ok {
		return
	}
	level, _ := s.reg.Blocks.States(b)[statename.HoneyLevel].(int32)
	if level >= hiveHoneyMax {
		return
	}
	level++
	if rand.IntN(hiveHoneyBonusOdds) == 0 { //nolint:gosec // gameplay randomness
		level++
	}
	s.setHoneyLevel(r, pos, min(level, hiveHoneyMax))
}

// setHoneyLevel sets the hive's honey_level, telling neighbours as BDS's setBlock does.
func (s *Host) setHoneyLevel(r *world.Region, pos cube.Pos, level int32) {
	b, ok := r.Block(pos, 0)
	if !ok {
		return
	}
	if now := s.withState(b, statename.HoneyLevel, max(level, 0)); now != b && r.SetBlock(pos, 0, now) {
		r.UpdateNeighbours(pos)
	}
}

// placedHive clears a player-placed hive's spawnBees, as BDS does: only hives the world makes
// come with bees.
func (s *Host) placedHive(r *world.Region, pl *Placement) {
	if !isHiveName(s.reg.Blocks.Name(pl.Block)) {
		return
	}
	if h, ok := BeehiveAt(r, pl.Pos); ok {
		h.SetSpawnBees(false)
	}
	s.hiveFromItem(r, pl.Pos, pl.Item.Tag)
}

// hiveTestRadius is how far from the player the hive test reaches, in blocks.
const hiveTestRadius = 8

// HiveTest is the -testcmds stand-in that speeds up watching bees: on every beehive and bee
// nest within 8 blocks of p it sets honey_level to honey (when honey is 0 to 5) and, with
// rush, ends every bee's stay so it leaves on its next exit roll. Not BDS behaviour; only for
// testing. Runs: any goroutine; the change happens on p's region.
func (s *Host) HiveTest(p *Player, honey int32, rush bool) bool {
	return p.Run(func(p *Player) {
		r := p.entity.Region()
		if r == nil {
			return
		}
		at := p.entity.Position()
		c := world.BlockAt(at)
		s.eachHiveNear(r, c, func(pos cube.Pos, h *Beehive) {
			if honey >= 0 && honey <= hiveHoneyMax {
				s.setHoneyLevel(r, pos, honey)
			}
			if rush {
				for i := range h.bees {
					h.bees[i].ticks = 0
				}
				h.changed()
			}
		})
	})
}

// eachHiveNear calls f for every hive block entity in the cube of hiveTestRadius around c.
func (s *Host) eachHiveNear(r *world.Region, c cube.Pos, f func(cube.Pos, *Beehive)) {
	for x := -hiveTestRadius; x <= hiveTestRadius; x++ {
		for y := -hiveTestRadius; y <= hiveTestRadius; y++ {
			for z := -hiveTestRadius; z <= hiveTestRadius; z++ {
				pos := c.Add(cube.Pos{x, y, z})
				if h, ok := BeehiveAt(r, pos); ok {
					f(pos, h)
				}
			}
		}
	}
}

// GrowCrop is a mob's minecraft:grows_crop growing the crop at p, matching BDS 1.26.60: a cave
// vine grows as bone meal grows it (berries), any other crop one growth step, and the crop
// growth particles show either way. A growth with no block state (a sweet berry bush past its
// last) leaves the block as it is. Runs: owner of the region.
func (s *Host) GrowCrop(r *world.Region, p behavior.Pos, _ *mob.Mob) {
	pos := cube.Pos{int(p.X), int(p.Y), int(p.Z)}
	b, ok := r.Block(pos, 0)
	if !ok {
		return
	}
	if isCaveVineName(s.reg.Blocks.Name(b)) {
		if s.farm != nil {
			s.farm.Fertilize(r, pos, false, false)
		}
	} else {
		g, _ := s.reg.Blocks.States(b)[statename.Growth].(int32)
		if grown := s.withState(b, statename.Growth, g+1); grown != b && r.SetBlock(pos, 0, grown) {
			r.UpdateNeighbours(pos)
		}
	}
	levelEvent(r, pos, blockVec(pos), packet.LevelEventParticleCropGrowth, 0)
}

// isCaveVineName reports a cave vine, with or without berries.
func isCaveVineName(name string) bool {
	switch name {
	case blockname.CaveVines, blockname.CaveVinesBodyWithBerries, blockname.CaveVinesHeadWithBerries:
		return true
	}
	return false
}

// The mob hooks the hive and crop code answer.
var (
	_ mob.BlockEventEnv = (*Host)(nil)
	_ mob.CropEnv       = (*Host)(nil)
)
