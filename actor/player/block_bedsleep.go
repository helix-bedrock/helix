package player

import (
	"encoding/json"
	"math"
	"sync/atomic"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/component"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/block/blockuse"
	"github.com/helix-bedrock/helix/game/daytime"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// Sleeping, as BDS runs it: whether a player may lie down in a bed, lying down, getting up,
// the sleep counter and the night that enough sleepers skip.

// The box around a bed's head, by its lower corner, in which a monster keeps players up: this far
// on x and z, and up and down.
const (
	bedMonsterSide = 8
	bedMonsterUp   = 5
	// bedMonsterGrow is how far outside the box the chunks are searched for a monster whose
	// middle is outside it: more than half of the widest one's box.
	bedMonsterGrow = 16
)

// The answers of startSleepInBed, as BDS numbers them.
const (
	sleepOK = iota
	sleepNotPossible
	sleepNotNow
	sleepTooFar
	sleepOther
	sleepNotSafe
	sleepObstructed
)

// sleepMessages are what a refused sleeper is told.
var sleepMessages = map[int]string{
	sleepNotNow: "tile.bed.noSleep", sleepTooFar: "tile.bed.tooFar", sleepNotSafe: "tile.bed.notSafe",
	sleepObstructed: "tile.bed.obstructed",
}

// sleepState is where a player is with sleeping. The region owns it; info is a copy for
// the global owner's sleep count.
type sleepState struct {
	// asleep says the player lies in the bed whose head is at bed.
	asleep bool
	bed    cube.Pos
	// counter is BDS's SleepCounterComponent.
	counter int32
	// sinceRest is how many ticks ago the player last slept, which brings phantoms. The region
	// counts it, the natural spawner of any region reads it.
	sinceRest atomic.Int32
	// info is sleepInfo's bits, for the global owner.
	info atomic.Uint32
	// wake is set by the global owner once the night is over: the player gets up at its next
	// tick, before it is counted again.
	wake atomic.Bool
}

// The bits of sleepState.info.
const (
	// sleepCounts is a player the sleep count looks at: alive and not a spectator.
	sleepCounts = 1 << iota
	sleepAsleep
	// sleepRested is a sleeper whose counter reached sleepFull.
	sleepRested
)

// Sleeping reports whether the player lies in a bed. Runs: owner of its region.
func (p *Player) Sleeping() bool { return p.sleep.asleep }

// trySleep matches BDS: a bed someone else sleeps in is occupied; a stale occupied
// bit is cleared; then the player tries to sleep and is told why not.
func (p *Player) trySleep(r *world.Region, head cube.Pos, setSpawn bool) {
	blocks := p.s.reg.Blocks
	b, _ := r.Block(head, 0)
	if blockuse.BedIsOccupied(blocks, b) {
		if p.s.sleeperAt(r, head, p) {
			p.tell(messagekey.TileBedOccupied)
			return
		}
		p.setOccupied(r, head, false)
	}
	res := p.startSleep(r, head, setSpawn)
	if res == sleepOK {
		p.setOccupied(r, head, true)
		return
	}
	if key, ok := sleepMessages[res]; ok {
		p.tell(key)
	}
}

// sleeperAt reports whether a player other than p sleeps in the bed with its head at head.
func (s *Host) sleeperAt(r *world.Region, head cube.Pos, p *Player) bool {
	at := blockVec(head)
	for _, e := range r.AppendEntitiesIn(nil, at[0]-1, at[2]-1, at[0]+2, at[2]+2) {
		if o, ok := e.Owner().(*Player); ok && o != p && o.sleep.asleep && o.sleep.bed == head {
			return true
		}
	}
	return false
}

// setOccupied sets the occupied bit of both halves of the bed with its head at head.
func (p *Player) setOccupied(r *world.Region, head cube.Pos, on bool) {
	blocks := p.s.reg.Blocks
	b, ok := r.Block(head, 0)
	if !ok || !blockuse.IsBed(blocks, b) {
		return
	}
	r.SetBlock(head, 0, blockuse.BedSet(blocks, b, blockuse.BedOccupied, on))
	foot := blockuse.BedOther(blocks, head, b)
	if f, isF := r.Block(foot, 0); isF && blocks.Name(f) == blocks.Name(b) {
		r.SetBlock(foot, 0, blockuse.BedSet(blocks, f, blockuse.BedOccupied, on))
	}
}

// tell sends the player a message to translate.
func (p *Player) tell(key string) {
	p.send(&packet.Text{TextType: packet.TextTypeTranslation, NeedsTranslation: true, Message: key})
	p.flush()
}

// startSleep matches BDS as far as Helix has its parts:
// the bed under water, distance, a place to get up, the spawn point, the time of day, monsters
// near the bed, then getting off what the player rides and lying down.
func (p *Player) startSleep(r *world.Region, head cube.Pos, setSpawn bool) int {
	if extra, ok := r.Block(head, 1); ok && p.s.reg.Blocks.Properties(extra).Material == registry.MaterialWater && !p.breathesWater() {
		return sleepOther
	}
	if p.sleep.asleep || p.dead() {
		return sleepOther
	}
	if res := p.bedEnter(head, p.sleepCheck(r, head, setSpawn)); res != sleepOK {
		return res
	}
	if p.sleep.asleep || p.dead() || p.entity.Region() != r {
		// A listener put the player elsewhere.
		return sleepOther
	}
	if p.vehicle != nil {
		if !p.dismountAllowed(p.vehicle) {
			return sleepOther
		}
		p.leaveVehicle()
	}
	p.lieDown(r, head)
	return sleepOK
}

// sleepCheck is the rest of BDS's checks: distance, a place to get up, the spawn point, the
// time of day, then monsters near.
func (p *Player) sleepCheck(r *world.Region, head cube.Pos, setSpawn bool) int {
	feet := p.feet()
	if abs32(feet[0]-float32(head[0])) > bedReachSide || abs32(feet[1]-float32(head[1])) > bedReachUp || abs32(feet[2]-float32(head[2])) > bedReachSide {
		return sleepTooFar
	}
	if _, ok := p.s.standUpSpot(r, head, nil); !ok {
		return sleepObstructed
	}
	if setSpawn && p.setBedSpawn(head) {
		p.tell(messagekey.TileBedRespawnSet)
	}
	if p.s.clock != nil {
		if daytime.SkyDarken(p.s.clock.Time(), p.s.clock.Cycle(), p.s.Rain(nil), p.s.Thunder(nil)) < minSkyDarken {
			return sleepNotNow
		}
	}
	if p.monstersNearBed(r, head) {
		return sleepNotSafe
	}
	return sleepOK
}

// monstersNearBed reports a monster that keeps the player out of the bed with its head at head:
// any kind BDS counts as one, whatever it is doing, whose box reaches into the box around the
// bed. Nobody in creative and nobody in a peaceful world is kept up.
func (p *Player) monstersNearBed(r *world.Region, head cube.Pos) bool {
	if p.creative() || p.s.Difficulty() == DifficultyPeaceful {
		return false
	}
	at, reach := blockVec(head), mgl32.Vec3{bedMonsterSide, bedMonsterUp, bedMonsterSide}
	for _, e := range r.AppendActorsTouching(nil, at.Sub(reach), at.Add(reach), bedMonsterGrow) {
		if m, ok := e.Owner().(*Mob); ok && mob.MonsterType(m.Type()) {
			return true
		}
	}
	return false
}

// breathesWater reports whether the player may sleep in a bed under water.
func (p *Player) breathesWater() bool {
	if _, ok := p.Effect(EffectWaterBreathing); ok {
		return true
	}
	if _, ok := p.Effect(EffectConduitPower); ok {
		return true
	}
	for _, it := range p.Armour().Items() {
		for _, e := range it.Enchants() {
			if e.ID == item.EnchantRespiration && e.Level > 0 {
				return true
			}
		}
	}
	return false
}

// lieDown puts the player in the bed: its small box, its place on the bed and the sleeping
// flags, as BDS's success path does.
func (p *Player) lieDown(r *world.Region, head cube.Pos) {
	blocks := p.s.reg.Blocks
	b, _ := r.Block(head, 0)
	height := float32(bedSleepHeight)
	if blocks.Name(b) == blockuse.StrawBed {
		height = strawSleepHeight
	}
	p.sleep.asleep, p.sleep.bed, p.sleep.counter = true, head, 0
	clearBedPet(r, head)
	facing := blockuse.BedFacing(blocks, b)
	rot := p.entity.Rotation()
	rot.Yaw = bedYaw[facing]
	rot.HeadYaw = rot.Yaw
	at := positionAt(floorCenter(head).Add(mgl32.Vec3{0, height, 0}))
	applyMovement(p, moveTo(at, rot, p.entity.Tick()))
	p.showSleep()
}

// sleepData adds what a client needs to show the player in its bed or out of it: the sleep
// flag, the bed, and the box, which is tiny asleep.
func (p *Player) sleepData(meta protocol.EntityMetadata) {
	var flags byte
	width, height := float32(playerWidth), float32(playerHeight)
	if p.sleep.asleep {
		flags = 1 << playerFlagSleep
		width, height = sleepSize, sleepSize
	}
	meta[protocol.EntityDataKeyPlayerFlags], meta[protocol.EntityDataKeyBedPosition] = flags, blockPos(p.sleep.bed)
	meta[protocol.EntityDataKeyWidth], meta[protocol.EntityDataKeyHeight] = width, height
}

// showSleep tells everyone, the player too, whether it sleeps.
func (p *Player) showSleep() {
	meta := protocol.EntityMetadata{protocol.EntityDataKeyFlags: p.actorFlags()}
	p.sleepData(meta)
	pk := actorDataAt(p.runtimeID, meta, p.entity.Tick())
	p.entity.Send(pk)
	p.send(pk)
	p.flush()
}

// StopSleeping gets the player out of bed, as BDS's stopSleepInBed: the bed is free again,
// the player stands up beside it and a straw bed is used up. It is a forced wake: a pet on
// the bed gives no gift. Runs: owner of its region.
func (p *Player) StopSleeping() { p.stopSleep(true) }

// stopSleep is StopSleeping; forced is false only for the wake after a slept-through night.
func (p *Player) stopSleep(forced bool) {
	if !p.sleep.asleep || p.entity == nil {
		return
	}
	p.sleep.asleep = false
	r := p.entity.Region()
	head := p.sleep.bed
	p.send(&packet.Animate{ActionType: packet.AnimateActionStopSleep, EntityRuntimeID: p.runtimeID})
	if r != nil {
		blocks := p.s.reg.Blocks
		b, _ := r.Block(head, 0)
		if blockuse.IsBed(blocks, b) {
			p.wakePet(r, head, forced)
			p.setOccupied(r, head, false)
			pos := p.entity.Position()
			at, ok := p.s.standUpSpot(r, head, &pos)
			if !ok {
				at = head.Side(cube.FaceUp)
			}
			stand := positionIn(at)
			applyMovement(p, moveTo(stand, p.entity.Rotation(), p.entity.Tick()))
			if blocks.Name(b) == blockuse.StrawBed {
				p.s.useUpStrawBed(r, head, b)
			}
		}
	}
	p.showSleep()
	if ev := &p.s.game.bedLeaveEv; ev.Has() {
		ev.fire(&BedLeaveEvent{Player: p, Bed: head, Morning: !forced})
	}
}

// useUpStrawBed takes away a straw bed slept in: both halves, with BDS's break particles and
// sound and no drop.
func (s *Host) useUpStrawBed(r *world.Region, head cube.Pos, b uint32) {
	blocks := s.reg.Blocks
	foot := blockuse.BedOther(blocks, head, b)
	air := blocks.Air()
	levelEvent(r, head, blockVec(head), packet.LevelEventParticlesDestroyBlockNoSound, int32(blocks.Hash(b))) //nolint:gosec // hashes are sent as int32
	r.SetBlock(head, 0, air)
	if f, ok := r.Block(foot, 0); ok && blocks.Name(f) == blockuse.StrawBed {
		r.SetBlock(foot, 0, air)
		r.UpdateNeighbours(foot)
	}
	r.UpdateNeighbours(head)
	playSound(r, head, s.blockSound(packet.SoundEventStrawBedBreakLeave, blockVec(head), b), nil)
}

// standUpSpot matches BDS: the first of standUpSpots, turned for the bed, with
// something to stand on and room to stand, the safe ones first. from is where the sleeper
// is, which picks the side to look on first; nil starts on the usual side.
func (s *Host) standUpSpot(r *world.Region, head cube.Pos, from *mgl32.Vec3) (cube.Pos, bool) {
	blocks := s.reg.Blocks
	b, ok := r.Block(head, 0)
	if !ok || !blockuse.IsBed(blocks, b) {
		return cube.Pos{}, false
	}
	facing := blockuse.BedFacing(blocks, b)
	spots := &standUpSpots
	if from != nil {
		cx, cz := float32(head[0])+0.5, float32(head[2])+0.5
		switch facing {
		case direction.South:
			if from[0] > cx {
				spots = &standUpOther
			}
		case direction.West:
			if from[2] > cz {
				spots = &standUpOther
			}
		case direction.North:
			if from[0] < cx {
				spots = &standUpOther
			}
		case direction.East:
			if from[2] < cz {
				spots = &standUpOther
			}
		}
	}
	air := blocks.Air()
	var fallback cube.Pos
	found := false
	for _, o := range spots {
		at := head.Add(turnSpot(o, standUpTurn[facing]))
		if !s.standable(r, at.Side(cube.FaceDown)) {
			continue
		}
		in, _ := r.Block(at, 0)
		inBed := blockuse.IsBed(blocks, in)
		if !inBed && (s.solidBlock(in) || isEndPortalName(blocks.Name(in))) {
			continue
		}
		if above, _ := r.Block(at.Side(cube.FaceUp), 0); above != air {
			continue
		}
		if inBed {
			if above2, _ := r.Block(at.Add(cube.Pos{0, 2, 0}), 0); above2 != air {
				continue
			}
		}
		under, _ := r.Block(at.Side(cube.FaceDown), 0)
		if !s.dangerous(in) && !s.dangerous(under) {
			return at, true
		}
		if !found {
			fallback, found = at, true
		}
	}
	return fallback, found
}

// turnSpot turns a stand-up spot as BDS does for each facing.
func turnSpot(o cube.Pos, turn uint8) cube.Pos {
	switch turn {
	case 1:
		return cube.Pos{-o[2], o[1], o[0]}
	case 2:
		return cube.Pos{-o[0], o[1], -o[2]}
	case 3:
		return cube.Pos{o[2], o[1], -o[0]}
	}
	return o
}

// standable reports whether the block at pos has a collision box to stand on.
func (s *Host) standable(r *world.Region, pos cube.Pos) bool {
	b, ok := r.Block(pos, 0)
	return ok && len(s.reg.Blocks.Properties(b).Collision) > 0
}

// dangerous reports whether a block hurts whoever stands on or in it.
func (s *Host) dangerous(b uint32) bool {
	return dangerousToStand[s.reg.Blocks.Name(b)] || s.reg.Blocks.Properties(b).Material == registry.MaterialLava
}

// tickSleep is BDS's sleep counter and the end of a sleep whose bed went, then the copy the
// global owner counts with.
func (p *Player) tickSleep() {
	if p.sleep.wake.Swap(false) {
		p.stopSleep(false)
	}
	if p.sleep.asleep {
		if r := p.entity.Region(); r != nil {
			if b, ok := r.Block(p.sleep.bed, 0); !ok || !blockuse.IsBed(p.s.reg.Blocks, b) {
				p.StopSleeping()
			}
		}
	}
	switch {
	case p.sleep.asleep:
		p.sleep.counter = min(p.sleep.counter+1, sleepFull)
	case p.sleep.counter > 0:
		p.sleep.counter++
		if p.sleep.counter >= sleepWake {
			p.sleep.counter = 0
		}
	}
	p.countSinceRest()
	var info uint32
	if !p.dead() && !p.spectating() {
		info |= sleepCounts
	}
	if p.sleep.asleep {
		info |= sleepAsleep
		if p.sleep.counter >= sleepFull {
			info |= sleepRested
		}
	}
	p.sleep.info.Store(info)
}

// restedTicks is sleepState.sinceRest of one asleep or just back from the dead.
const restedTicks = 1

// sinceRestTag is BDS's key for sleepState.sinceRest in a player's save.
const sinceRestTag = "TimeSinceRest"

// countSinceRest is BDS's count of the time without sleep: it stands still for a spectator and
// starts again asleep and while the doInsomnia game rule is off.
func (p *Player) countSinceRest() {
	switch {
	case p.spectating():
	case p.sleep.asleep || !p.s.rules().DoInsomnia:
		p.sleep.sinceRest.Store(restedTicks)
	default:
		p.sleep.sinceRest.Add(1)
	}
}

// insomniaTicks is after how many ticks without sleep phantoms may come, from the player's entity
// file; 0 for one without the component.
func insomniaTicks(def json.RawMessage) int32 {
	var f struct {
		Entity struct {
			Components map[string]json.RawMessage `json:"components"`
		} `json:"minecraft:entity"`
	}
	if len(def) == 0 || json.Unmarshal(def, &f) != nil {
		return 0
	}
	raw, ok := f.Entity.Components[component.InsomniaName]
	conf := state.DefaultInsomnia()
	if !ok || json.Unmarshal(raw, &conf) != nil {
		return 0
	}
	return conf.Ticks()
}

// mode is the player's game mode with the world's put in for the default.
func (p *Player) mode() int32 {
	if p.gameMode == GameModeDefault {
		return p.s.level.GameMode
	}
	return p.gameMode
}

// sleepTick is ServerPlayerSleepManager on the global owner: once enough of those who count
// sleep (playerssleepingpercentage, at least one) and have slept long enough, the night is
// skipped and every sleeper wakes. Global owner only.
func (s *Host) sleepTick() {
	g := s.global
	var total, rested, asleep int
	for _, p := range g.order {
		info := p.sleep.info.Load()
		if info&sleepCounts == 0 {
			continue
		}
		total++
		if info&sleepAsleep != 0 {
			asleep++
		}
		if info&sleepRested != 0 {
			rested++
		}
	}
	if total == 0 || asleep == 0 {
		return
	}
	need := max(1, int(math.Ceil(float64(total)*float64(s.rules().PlayersSleepingPercentage)/100)))
	if rested < need {
		return
	}
	if s.clock != nil && s.rules().DoDayLightCycle {
		s.skipNight()
	}
	if w := s.weather.Load(); w != nil {
		w.Stop()
	}
	for _, p := range g.order {
		if p.sleep.info.Load()&sleepAsleep == 0 {
			continue
		}
		p.sleep.wake.Store(true)
		p.sleep.info.Store(p.sleep.info.Load() &^ (sleepAsleep | sleepRested))
	}
}
