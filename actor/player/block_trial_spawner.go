package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/eventname"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/block/spawner"
	"github.com/helix-bedrock/helix/game/particle"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// TrialSpawner is a trial spawner's block entity (BDS's "TrialSpawner"): its players, mobs, loot rolls,
// sounds and particles. What it does when, and how it is saved, is block/spawner. Runs: owner of its
// chunk.
type TrialSpawner struct {
	// s is the server.
	s *Host
	// rules is its state and what it does when.
	rules spawner.Trial
	// met is the buffer a player scan fills.
	met []int64
}

// newTrialSpawner is a trial spawner with BDS's defaults and no mobs.
func (s *Host) newTrialSpawner() *TrialSpawner {
	return &TrialSpawner{s: s, rules: s.game.trials.NewTrial()}
}

// loadTrialSpawner reads a saved trial spawner as BDS does.
func (s *Host) loadTrialSpawner(saved map[string]any) *TrialSpawner {
	return &TrialSpawner{s: s, rules: s.game.trials.LoadTrial(saved)}
}

// KeepBlockEntity keeps the spawner through its changes of state.
func (t *TrialSpawner) KeepBlockEntity(block uint32) bool {
	return t.s.reg.Blocks.Name(block) == blockname.TrialSpawner
}

// SaveData is the spawner as BDS saves it.
func (t *TrialSpawner) SaveData(pos cube.Pos) map[string]any { return t.rules.Save(pos) }

// NetworkData is what clients get: where it is and the mob it spawns next.
func (t *TrialSpawner) NetworkData(pos cube.Pos) map[string]any { return t.rules.Network(pos) }

// trialBlock is the spawner's block state: its state and ominous flag.
func (t *TrialSpawner) trialBlock(block uint32) (state int32, ominous bool) {
	st := t.s.reg.Blocks.States(block)
	state, _ = st[statename.TrialSpawnerState].(int32)
	switch v := st[statename.Ominous].(type) {
	case uint8:
		ominous = v != 0
	case bool:
		ominous = v
	}
	return state, ominous
}

// setBlock sets the spawner's state and ominous flag; block is its block now.
func (t *TrialSpawner) setBlock(r *world.Region, pos cube.Pos, block uint32, state int32, ominous bool) {
	next := t.s.withState(block, statename.TrialSpawnerState, state)
	next = t.s.withState(next, statename.Ominous, nbtnum.Bool(ominous))
	if next != block {
		r.SetBlock(pos, 0, next)
	}
	r.SaveBlockEntity(pos)
}

// spawnAllowed is BDS's check: not peaceful, and the world's mob spawning rule on.
func (t *TrialSpawner) spawnAllowed() bool {
	return t.s.Difficulty() != 0 && t.s.rules().DoMobSpawning
}

// TickBlockEntity is BDS's server tick of the spawner.
func (t *TrialSpawner) TickBlockEntity(r *world.Region, pos cube.Pos) {
	block, ok := r.Block(pos, 0)
	if !ok || t.s.reg.Blocks.Name(block) != blockname.TrialSpawner {
		return
	}
	state, ominous := t.trialBlock(block)
	now := r.CurrentTick()
	cfg := t.rules.Config(ominous)
	t.tickTracked(r, pos)
	if t.rules.Next() == nil && len(cfg.Mobs) > 0 {
		t.rollSpawnData(r, pos, cfg)
	}
	switch state {
	case spawner.Inactive:
		if t.rules.Next() != nil {
			t.setBlock(r, pos, block, spawner.Waiting, ominous)
		}
	case spawner.Waiting, spawner.Active:
		if !t.spawnAllowed() {
			changed := t.rules.Clear()
			if state != spawner.Waiting {
				t.setBlock(r, pos, block, spawner.Waiting, ominous)
			} else if changed {
				r.SaveBlockEntity(pos)
			}
			return
		}
		if spawner.ScanTick(pos, now) {
			if t.scan(r, pos, now, true, ominous) {
				ominous = true
				block, _ = r.Block(pos, 0)
				cfg = t.rules.Config(true)
			}
		}
		if state == spawner.Waiting && t.rules.Start() {
			state = spawner.Active
			t.setBlock(r, pos, block, state, ominous)
		}
		if state == spawner.Active {
			t.tickActive(r, pos, block, now, cfg, ominous)
		}
	case spawner.WaitingEject:
		if t.rules.PickReward(r.Rand(), now, cfg) {
			t.setBlock(r, pos, block, spawner.Ejecting, ominous)
		}
	case spawner.Ejecting:
		if !t.rules.RewardDue(now, cfg) {
			return
		}
		if len(t.rules.Players()) == 0 {
			playSound(r, pos, soundEvent{name: packet.SoundEventTrialSpawnerCloseShutter, pos: blockVec(pos), extra: -1}, nil)
			t.setBlock(r, pos, block, spawner.Cooling, ominous)
			return
		}
		t.ejectReward(r, pos, block, ominous)
	case spawner.Cooling:
		// A cooling spawner registers players only by turning ominous, and then starts an
		// ominous run at once, as BDS 1.26.70.
		if !ominous && spawner.ScanTick(pos, now) && t.scan(r, pos, now, false, false) {
			block, _ = r.Block(pos, 0)
			ominous = true
		}
		if t.rules.Start() {
			t.setBlock(r, pos, block, spawner.Active, ominous)
			return
		}
		if t.rules.Rested(now) {
			t.setBlock(r, pos, block, spawner.Waiting, false)
		}
	}
}

// SetEntity makes typ the only mob of both configs, which keep the rest, and starts the spawner
// afresh, as a spawn egg does on BDS 1.26.70, also in the middle of a run or while it cools
// down: the mobs it made stay, and an ominous spawner stays ominous.
func (t *TrialSpawner) SetEntity(r *world.Region, pos cube.Pos, typ string) {
	t.rules.SetMob(typ)
	r.SendBlockEntity(pos)
	if block, known := r.Block(pos, 0); known {
		_, ominous := t.trialBlock(block)
		t.setBlock(r, pos, block, spawner.Inactive, ominous)
	}
}

// tickTracked drops the tracked mobs that are gone, dead or too far.
func (t *TrialSpawner) tickTracked(r *world.Region, pos cube.Pos) {
	if len(t.rules.Mobs()) == 0 {
		return
	}
	corner := blockVec(pos)
	sc := t.s.scratch()
	defer sc.done()
	sc.list = r.AppendEntitiesIn(sc.list, corner[0]-spawner.TrackRange, corner[2]-spawner.TrackRange, corner[0]+spawner.TrackRange, corner[2]+spawner.TrackRange)
	list := sc.list
	if t.rules.KeepMobs(func(id int64) bool { return trialMobCounts(list, id, corner) }) {
		r.SaveBlockEntity(pos)
	}
}

// trialMobCounts reports the entity id among list still counts for the run of the spawner whose corner
// is at corner: there, alive and not too far.
func trialMobCounts(list []*world.Entity, id int64, corner mgl32.Vec3) bool {
	for _, e := range list {
		if e.UniqueID() == id {
			o, ok := e.Owner().(*Mob)
			return (!ok || !o.gone && !o.m.Dead()) && e.Position().Sub(corner).LenSqr() <= spawner.TrackRange*spawner.TrackRange
		}
	}
	return false
}

// scan is the player scan: Bad Omen becomes Trial Omen, players are registered when
// register is set, and the spawner turns ominous for a Trial Omen player in range. True
// when it turned ominous.
func (t *TrialSpawner) scan(r *world.Region, pos cube.Pos, now int64, register, ominous bool) bool {
	corner := blockVec(pos)
	limit := float32(t.rules.Range()) * float32(t.rules.Range())
	sc := t.s.scratch()
	defer sc.done()
	sc.list = r.AppendPlayers(sc.list)
	omen := false
	for _, e := range sc.list {
		p, ok := t.scanned(e, corner, limit)
		if !ok {
			continue
		}
		if amp, ok := p.Effect(EffectBadOmen); ok {
			p.RemoveEffect(EffectBadOmen)
			p.AddEffect(EffectTrialOmen, 0, spawner.OmenTicks(amp))
		}
		if _, ok := p.Effect(EffectTrialOmen); ok {
			omen = true
			p.SpawnParticle(particle.TrialOmenSingle, e.Position())
		}
	}
	turned := omen && !ominous
	if turned {
		// BDS turns the spawner first, then registers in the same scan: a spawner cooling
		// down takes the omen player and starts an ominous run.
		t.becomeOminous(r, pos, now)
		ominous, register = true, true
	}
	if !register {
		return turned
	}
	needSight := len(t.rules.Players()) == 0
	t.met = t.met[:0]
	for _, e := range sc.list {
		p, ok := t.scanned(e, corner, limit)
		if !ok || t.rules.Registered(e.UniqueID()) {
			continue
		}
		if needSight && !t.s.trialSees(r, pos, p.EyePosition(), float32(t.rules.Range())) {
			continue
		}
		t.met = append(t.met, e.UniqueID())
	}
	if t.rules.Register(now, t.met...) {
		event := int32(packet.LevelEventParticlesTrialSpawnerDetection)
		if ominous {
			event = packet.LevelEventParticlesTrialSpawnerDetectionCharged
		}
		levelEvent(r, pos, corner, event, int32(len(t.rules.Players()))) //nolint:gosec // a handful of players
		r.SaveBlockEntity(pos)
	}
	return turned
}

// scanned is e as a player the scan counts: alive, not creative or spectating, and within
// limit (the range squared) of the spawner's corner.
func (t *TrialSpawner) scanned(e *world.Entity, corner mgl32.Vec3, limit float32) (*Player, bool) {
	p, ok := e.Owner().(*Player)
	if !ok || p.entity == nil || p.dead() || p.creative() || p.spectating() {
		return nil, false
	}
	return p, e.Position().Sub(corner).LenSqr() <= limit
}

// becomeOminous turns the spawner ominous: its mobs vanish, and the run restarts on the
// ominous config.
func (t *TrialSpawner) becomeOminous(r *world.Region, pos cube.Pos, now int64) {
	block, ok := r.Block(pos, 0)
	if !ok {
		return
	}
	state, _ := t.trialBlock(block)
	t.setBlock(r, pos, block, state, true)
	levelEvent(r, pos, blockVec(pos), packet.LevelEventParticlesTrialSpawnerBecomeCharged, 0)
	if len(t.rules.Mobs()) > 0 {
		corner := blockVec(pos)
		sc := t.s.scratch()
		sc.list = r.AppendEntitiesIn(sc.list, corner[0]-spawner.TrackRange, corner[2]-spawner.TrackRange, corner[0]+spawner.TrackRange, corner[2]+spawner.TrackRange)
		for _, e := range sc.list {
			o, ok := e.Owner().(*Mob)
			if !ok || o.gone || !t.rules.Tracked(e.UniqueID()) {
				continue
			}
			at := e.Position()
			levelEvent(r, world.BlockAt(at), at, packet.LevelEventParticlesTrialSpawnerSpawning, 1)
			playSound(r, world.BlockAt(at), soundEvent{name: packet.SoundEventTrialSpawnerSpawnMob, pos: at, extra: -1}, nil)
			o.remove(e)
		}
		sc.done()
	}
	t.rules.TurnOminous(now)
	t.rollSpawnData(r, pos, t.rules.Config(true))
	r.SendBlockEntity(pos)
}

// tickActive is an active tick: the finish check, a spawn when one is due, and an ominous
// run's item drops.
func (t *TrialSpawner) tickActive(r *world.Region, pos cube.Pos, block uint32, now int64, cfg *spawner.Config, ominous bool) {
	if t.rules.Finished(now, cfg) {
		playSound(r, pos, soundEvent{name: packet.SoundEventTrialSpawnerOpenShutter, pos: blockVec(pos), extra: -1}, nil)
		t.setBlock(r, pos, block, spawner.WaitingEject, ominous)
		return
	}
	if ominous && spawner.ItemDue(now) {
		t.dropOminousItem(r, pos, cfg)
	}
	if t.rules.SpawnDue(now, cfg) {
		t.spawnMob(r, pos, now, cfg, ominous)
	}
}

// spawnMob tries one spawn of the current mob; a spot that fails changes nothing, and the
// spawner tries again next tick.
func (t *TrialSpawner) spawnMob(r *world.Region, pos cube.Pos, now int64, cfg *spawner.Config, ominous bool) {
	sd := t.rules.Next()
	if sd == nil {
		return
	}
	s := t.s
	at := cfg.Spot(r.Rand(), pos)
	b := world.BlockAt(at)
	id, ok := r.Block(b, 0)
	if !ok {
		return
	}
	if s.solidBlocking(id) {
		return
	}
	if !cfg.InRange(pos, b) {
		return
	}
	if !s.trialSees(r, pos, at, spawner.SightRange) {
		return
	}
	made, ok := t.makeActor(r, sd, at)
	if !ok {
		return
	}
	data := int32(nbtnum.Bool(ominous))
	levelEvent(r, b, at, packet.LevelEventParticlesTrialSpawnerSpawning, data)
	playSound(r, b, soundEvent{name: packet.SoundEventTrialSpawnerSpawnMob, pos: at, extra: -1}, nil)
	levelEvent(r, pos, blockVec(pos), packet.LevelEventParticlesTrialSpawnerSpawning, data)
	t.rules.Spawned(made, now, cfg)
	t.rollSpawnData(r, pos, cfg)
}

// makeActor makes the spawner's actor sd at the spot, a mob or, as BDS does, any other (a minecart), and
// gives its unique ID. False when there is no such actor.
func (t *TrialSpawner) makeActor(r *world.Region, sd *spawner.Mob, at mgl32.Vec3) (int64, bool) {
	s := t.s
	if e, ok := s.placeActor(r, sd.Type, at, 0, ""); ok {
		if e == nil {
			return 0, false
		}
		return e.UniqueID(), true
	}
	method, event := definition.InitSpawned, ""
	if sd.Baby {
		method, event = definition.InitEvent, eventname.AsBaby
	}
	// Facing yaw 0 and pitch 0, as BDS: the spawner does not turn the mob.
	o, ok := s.newMob(sd.Type, at, 0, method, event)
	if !ok {
		return 0, false
	}
	geared := sd.Gear != nil && s.entityLoot != nil && s.entityLoot.Has(sd.Gear.Table)
	if geared {
		o.needEquip = false
	}
	o.m.SetPersistent()
	if !o.spawn(r, SpawnSpawner) {
		return 0, false
	}
	if geared {
		o.equipTrial(sd.Gear)
	}
	return int64(o.m.ID()), true
}

// rollSpawnData picks the next mob by weight from cfg and shows it. Mobs that all weigh nothing give none.
func (t *TrialSpawner) rollSpawnData(r *world.Region, pos cube.Pos, cfg *spawner.Config) {
	if t.rules.Roll(r.Rand(), cfg) {
		r.SendBlockEntity(pos)
	}
}

// trialSees reports the spawner at pos seen from from, as BDS: from is at most reach from the
// spawner's centre, and a ray from from to that centre through the blocks' camera shapes
// (liquids have none) first hits the spawner's own block.
func (s *Host) trialSees(r *world.Region, pos cube.Pos, from mgl32.Vec3, reach float32) bool {
	to := blockCenter(pos)
	if to.Sub(from).Len() > reach {
		return false
	}
	_, at, _, _, hit := s.cameraClip(r, from, to)
	return hit && at == pos
}

// trialEquipSlots are the mobs' slots of the slots a trial spawner may give a drop chance.
var trialEquipSlots = map[spawner.Slot]int{
	spawner.SlotMainhand: mob.EquipMainhand, spawner.SlotOffhand: mob.EquipOffhand,
	spawner.SlotHead: mob.EquipHead, spawner.SlotChest: mob.EquipChest,
	spawner.SlotLegs: mob.EquipLegs, spawner.SlotFeet: mob.EquipFeet,
}

// equipTrial dresses the mob in its spawn data's gear, with the data's drop chances, as a
// trial spawner's ominous mobs are.
func (m *Mob) equipTrial(gear *spawner.Gear) {
	s := m.s
	for _, d := range s.entityLoot.Roll(gear.Table, m.lootContext(), nil) {
		for _, it := range s.lootStacks(d) {
			m.setItem(s.equipSlotFor(it), it)
		}
	}
	for _, d := range gear.Drops {
		m.items.drop[trialEquipSlots[d.Slot]] = d.Chance
	}
	m.sendEquipment()
}
