package player

import (
	"maps"
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/spawn"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/mob"
	"github.com/helix-bedrock/helix/server/particle"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// Trial spawners, as BDS 1.26.70 (helix-memory research note "trial spawner"). The block's
// trial_spawner_state runs 0 inactive, 1 waiting for players, 2 active, 3 waiting to eject,
// 4 ejecting, 5 cooldown; its ominous flag picks the ominous config. Each tick:
//
//   - Tracked mobs (only those it spawned) are dropped when gone, dead or more than 47
//     blocks from the block's corner.
//   - States 1 and 2 need spawning allowed (not peaceful, the world's domobspawning rule);
//     without it the run is cleared and the spawner waits in state 1.
//   - Every 20 ticks (offset by the position) in states 1, 2 and 5, players within the
//     spawner's range of its corner are looked for: not creative, alive, not spectating, and
//     only while nobody is registered, seen from the spawner's centre. Bad Omen becomes Trial
//     Omen (18000 ticks per level); a Trial Omen player in range turns the spawner ominous.
//     In states 1 and 2 new players are registered (LevelEvent 3611, 3615 when ominous).
//   - Active: a mob spawns every ticks_between_spawn while fewer than the total were spawned
//     and fewer than the simultaneous count live; the limits grow per registered player.
//     Ominous, an item spawner drops a loot item over a registered player every 160 ticks.
//     All spawned and none left: the cooldown starts and the spawner waits to eject.
//   - 40 ticks later a reward table is picked; every 30 ticks after one roll of it is thrown
//     out per registered player, then the cooldown runs out and the spawner waits again.
//
// Sight lines are a ray of camera shapes from the player's eyes (or the spawn spot) to the
// spawner's centre whose first block hit must be the spawner; glass, panes, iron bars and thin
// blocks (carpets, redstone wire, rails, snow layers) let it through (entity_camerashape.go).

// Trial spawner values (BDS 1.26.70).
const (
	// trialRequiredRange is the default range, in blocks, players are found in.
	trialRequiredRange = 14
	// trialScanInterval is the ticks between player scans.
	trialScanInterval = 20
	// trialTrackRange is how far, in blocks, a tracked mob may wander before it is forgotten.
	trialTrackRange = 47
	// trialFirstSpawnDelay is the least wait, in ticks, from a registration to a spawn.
	trialFirstSpawnDelay = 40
	// trialEjectDelay is the ticks from a finished run to the reward being picked.
	trialEjectDelay = 40
	// trialEjectInterval is the ticks between two reward throws.
	trialEjectInterval = 30
	// trialOmenTicks is the Trial Omen's duration per Bad Omen level.
	trialOmenTicks = 18000
	// trialItemSpawnerInterval is the ticks between an ominous run's item drops.
	trialItemSpawnerInterval = 160
	// trialPlayerHead is how far a player's head is above its feet for an ominous item drop
	// (BDS 1.26.70 packet capture).
	trialPlayerHead = 1.52
	// trialMobHead is a mob's head height for an ominous item drop, as a share of its height
	// (0.425 for a cave spider in a BDS 1.26.70 packet capture).
	trialMobHead = 0.85
	// trialSightRange is how far a spawn spot may be seen from the spawner.
	trialSightRange = 200
	// trialEjectHeight is how far above the block's corner rewards are thrown from, and where
	// the eject sound plays (BDS 1.26.70 packet capture: both at y + 1).
	trialEjectHeight = 1
	// trialEjectSpeedMin and trialEjectSpeedSpread give a reward's push towards +x and +z,
	// one random value for both: (min + random * spread) * 0.5.
	trialEjectSpeedMin    = 0.1
	trialEjectSpeedSpread = 0.05
	// trialEjectLift is a reward's upward speed.
	trialEjectLift = 0.2
	// trialEjectNoise is the standard deviation of the gaussian noise on each axis.
	trialEjectNoise = 0.045
)

// The trial spawner's states (its trial_spawner_state).
const (
	trialInactive int32 = iota
	trialWaiting
	trialActive
	trialWaitingEject
	trialEjecting
	trialCooldown
)

// The saved keys of a trial spawner (save order).
const (
	trialKeyRequiredRange = "required_player_range"
	trialKeyRegistered    = "registered_players"
	trialKeyCurrentMobs   = "current_mobs"
	trialKeyTotalSpawned  = "total_mobs_spawned"
	trialKeyNextSpawn     = "next_mob_spawns_at"
	trialKeyCooldownEnd   = "cooldown_end_at"
	trialKeySelectedLoot  = "selected_loot_table"
	trialKeySpawnData     = "spawn_data"
	// trialNetTypeID and trialNetWeight are the client's spawn_data fields: the mob's type
	// and its weight.
	trialNetTypeID        = "TypeId"
	trialNetWeight        = "Weight"
	trialKeyNormalConfig  = "normal_config"
	trialKeyOminousConfig = "ominous_config"
	// trialKeyUUID is the actor ID in each entry of the player and mob lists.
	trialKeyUUID = "uuid"
)

// TrialSpawner is a trial spawner's block entity (BDS's "TrialSpawner"). Runs: owner of its
// chunk.
type TrialSpawner struct {
	// s is the server.
	s *Host
	// requiredRange is how far, in blocks, players are found (saved per spawner).
	requiredRange int32
	// registered are the unique IDs of the players taking part in the run, in order.
	registered []int64
	// tracked are the unique IDs of the mobs it spawned that still count.
	tracked []int64
	// totalSpawned counts the run's spawns (not kills).
	totalSpawned int32
	// nextSpawn is the game tick the next mob may spawn at.
	nextSpawn int64
	// cooldownEnd is the game tick the cooldown ends at, 0 for none.
	cooldownEnd int64
	// selectedLoot is the reward table picked for this run, "" for none.
	selectedLoot string
	// spawnData is the mob it spawns next (and shows spinning inside), nil for none.
	spawnData *trialMob
	// normal and ominous are its two configs.
	normal, ominous trialConfig
	// saved is the data it was loaded with, written back for the fields not run here.
	saved map[string]any
}

// newTrialSpawner is a trial spawner with BDS's defaults and no mobs.
func (s *Host) newTrialSpawner() *TrialSpawner {
	return &TrialSpawner{s: s, requiredRange: trialRequiredRange, normal: defaultTrialConfig(), ominous: defaultTrialConfig()}
}

// loadTrialSpawner reads a saved trial spawner as BDS does: the ominous config starts as a
// copy of the normal one. A config given as a name (a trial chamber template's) is the
// named one.
func (s *Host) loadTrialSpawner(saved map[string]any) *TrialSpawner {
	t := s.newTrialSpawner()
	t.saved = maps.Clone(saved)
	if v, ok := tagInt(saved, trialKeyRequiredRange); ok {
		t.requiredRange = v
	}
	t.registered = readTrialIDs(saved[trialKeyRegistered])
	t.tracked = readTrialIDs(saved[trialKeyCurrentMobs])
	t.totalSpawned, _ = tagInt(saved, trialKeyTotalSpawned)
	t.nextSpawn, _ = saved[trialKeyNextSpawn].(int64)
	t.cooldownEnd, _ = saved[trialKeyCooldownEnd].(int64)
	if v, ok := saved[trialKeySelectedLoot].(string); ok {
		t.selectedLoot = trialLootPath(v)
	}
	t.normal = readConfigTag(t.normal, saved[trialKeyNormalConfig])
	t.ominous = readConfigTag(t.normal, saved[trialKeyOminousConfig])
	if d, ok := saved[trialKeySpawnData].(map[string]any); ok {
		if mb, ok := readTrialMob(d); ok {
			t.spawnData = &mb
		} else if id, ok := d[trialNetTypeID].(string); ok {
			t.spawnData = t.mobOfType(id)
		}
	}
	return t
}

// mobOfType is the configs' mob of type id, or a plain one when neither has it: BDS saves
// the current mob by its type alone.
func (t *TrialSpawner) mobOfType(id string) *trialMob {
	for _, cfg := range [...]*trialConfig{&t.normal, &t.ominous} {
		for i := range cfg.mobs {
			if cfg.mobs[i].typ == id {
				return &cfg.mobs[i]
			}
		}
	}
	mb := newTrialMob(id, false, "", 1)
	return &mb
}

// readConfigTag is base with a saved config applied: a compound's fields, or the trial
// chamber config a string names. Anything else is base.
func readConfigTag(base trialConfig, v any) trialConfig {
	switch c := v.(type) {
	case map[string]any:
		return readTrialConfig(base, c)
	case string:
		if named, ok := trialNamedConfig(c); ok {
			return named
		}
	}
	return base
}

// readTrialIDs reads a list of {uuid} compounds.
func readTrialIDs(v any) []int64 {
	l, _ := v.([]any)
	var out []int64
	for _, e := range l {
		if m, ok := e.(map[string]any); ok {
			if id, ok := m[trialKeyUUID].(int64); ok {
				out = append(out, id)
			}
		}
	}
	return out
}

// trialIDList is ids as a list of {uuid} compounds.
func trialIDList(ids []int64) []any {
	out := make([]any, 0, len(ids))
	for _, id := range ids {
		out = append(out, map[string]any{trialKeyUUID: id})
	}
	return out
}

// KeepBlockEntity keeps the spawner through its changes of state.
func (t *TrialSpawner) KeepBlockEntity(block uint32) bool {
	return t.s.reg.Blocks.Name(block) == blockname.TrialSpawner
}

// SaveData is the spawner as BDS saves it.
func (t *TrialSpawner) SaveData(pos cube.Pos) map[string]any {
	data := maps.Clone(t.saved)
	if data == nil {
		data = map[string]any{nbtkey.IsMovable: uint8(1)}
	}
	data[nbtkey.ID] = nbtkey.BlockEntityTrialSpawner
	data[nbtkey.X], data[nbtkey.Y], data[nbtkey.Z] = int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
	data[trialKeyRequiredRange] = t.requiredRange
	data[trialKeyRegistered] = trialIDList(t.registered)
	data[trialKeyCurrentMobs] = trialIDList(t.tracked)
	data[trialKeyTotalSpawned] = t.totalSpawned
	data[trialKeyNextSpawn] = t.nextSpawn
	data[trialKeyCooldownEnd] = t.cooldownEnd
	delete(data, trialKeySelectedLoot)
	if t.selectedLoot != "" {
		data[trialKeySelectedLoot] = t.selectedLoot
	}
	delete(data, trialKeySpawnData)
	if t.spawnData != nil {
		mob := maps.Clone(t.spawnData.data)
		if mob == nil {
			mob = map[string]any{}
		}
		mob[trialNetTypeID], mob[trialNetWeight] = t.spawnData.typ, t.spawnData.weight
		data[trialKeySpawnData] = mob
	}
	data[trialKeyNormalConfig] = t.normal.save()
	data[trialKeyOminousConfig] = t.ominous.save()
	return data
}

// NetworkData is what clients get: where it is and, as BDS 1.26.70 sends it (packet
// capture), only the current mob, as {spawn_data: {TypeId, Weight}}, from which the client
// draws the spinning mob; none while there is none.
func (t *TrialSpawner) NetworkData(pos cube.Pos) map[string]any {
	m := map[string]any{
		nbtkey.ID: nbtkey.BlockEntityTrialSpawner, nbtkey.IsMovable: uint8(1),
		nbtkey.X: int32(pos[0]), nbtkey.Y: int32(pos[1]), nbtkey.Z: int32(pos[2]), //nolint:gosec // block coordinates fit int32
	}
	if t.spawnData != nil {
		m[trialKeySpawnData] = map[string]any{trialNetTypeID: t.spawnData.typ, trialNetWeight: t.spawnData.weight}
	}
	return m
}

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
	next = t.s.withState(next, statename.Ominous, boolByte(ominous))
	if next != block {
		r.SetBlock(pos, 0, next)
	}
	r.SaveBlockEntity(pos)
}

// config is the config the spawner runs now.
func (t *TrialSpawner) config(ominous bool) *trialConfig {
	if ominous {
		return &t.ominous
	}
	return &t.normal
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
	cfg := t.config(ominous)
	t.tickTracked(r, pos)
	if t.spawnData == nil && len(cfg.mobs) > 0 {
		t.rollSpawnData(r, pos, cfg)
	}
	switch state {
	case trialInactive:
		if t.spawnData != nil {
			t.setBlock(r, pos, block, trialWaiting, ominous)
		}
	case trialWaiting, trialActive:
		if !t.spawnAllowed() {
			changed := t.clearRun()
			if state != trialWaiting {
				t.setBlock(r, pos, block, trialWaiting, ominous)
			} else if changed {
				r.SaveBlockEntity(pos)
			}
			return
		}
		if trialScanTick(pos, now) {
			if t.scan(r, pos, now, true, ominous) {
				ominous = true
				block, _ = r.Block(pos, 0)
				cfg = t.config(true)
			}
		}
		if state == trialWaiting && len(t.registered) > 0 {
			state, t.totalSpawned = trialActive, 0
			t.setBlock(r, pos, block, state, ominous)
		}
		if state == trialActive {
			t.tickActive(r, pos, block, now, cfg, ominous)
		}
	case trialWaitingEject:
		if trialPickDue(now, t.cooldownEnd, cfg.cooldown) {
			t.selectedLoot = pickTrialTable(cfg.eject)
			t.setBlock(r, pos, block, trialEjecting, ominous)
		}
	case trialEjecting:
		if !trialEjectDue(now, t.cooldownEnd, cfg.cooldown) {
			return
		}
		if len(t.registered) == 0 {
			playSound(r, pos, soundEvent{name: packet.SoundEventTrialSpawnerCloseShutter, pos: blockVec(pos), extra: -1}, nil)
			t.setBlock(r, pos, block, trialCooldown, ominous)
			return
		}
		t.ejectReward(r, pos, block, ominous)
	case trialCooldown:
		// A cooling spawner registers players only by turning ominous, and then starts an
		// ominous run at once, as BDS 1.26.70.
		if !ominous && trialScanTick(pos, now) && t.scan(r, pos, now, false, false) {
			block, _ = r.Block(pos, 0)
			ominous = true
		}
		if len(t.registered) > 0 {
			t.totalSpawned = 0
			t.setBlock(r, pos, block, trialActive, ominous)
			return
		}
		if now >= t.cooldownEnd {
			t.clearRun()
			t.cooldownEnd, t.spawnData = 0, nil
			t.setBlock(r, pos, block, trialWaiting, false)
		}
	}
}

// trialScanTick reports the tick a spawner at pos looks for players: one tick in 20, offset
// by a hash of its position in wrapping 32-bit integers, as BDS.
func trialScanTick(pos cube.Pos, now int64) bool {
	h := int32(pos[1]) ^ int32(pos[0])*3129871 ^ int32(pos[2])*116129781 //nolint:gosec // wraps as BDS's hash does
	h *= h*42317861 + 11
	return (now+int64(h))%trialScanInterval == 0
}

// trialPickDue reports the tick a finished run picks its reward: 40 ticks after it finished
// (the cooldown's start, end - cooldown).
func trialPickDue(now, end int64, cooldown int32) bool {
	return now >= end-int64(cooldown)+trialEjectDelay
}

// trialEjectDue reports a tick a reward is thrown on: every 30 ticks counted from the finish.
func trialEjectDue(now, end int64, cooldown int32) bool {
	return (now-(end-int64(cooldown)))%trialEjectInterval == 0
}

// clearRun forgets the run: counters, players, tracked mobs and the next spawn time. True
// when there was anything to forget.
func (t *TrialSpawner) clearRun() bool {
	changed := t.totalSpawned != 0 || t.nextSpawn != 0 || len(t.registered) != 0 || len(t.tracked) != 0
	t.totalSpawned, t.nextSpawn = 0, 0
	t.registered, t.tracked = t.registered[:0], t.tracked[:0]
	return changed
}

// tickTracked drops the tracked mobs that are gone, dead or too far.
func (t *TrialSpawner) tickTracked(r *world.Region, pos cube.Pos) {
	if len(t.tracked) == 0 {
		return
	}
	corner := blockVec(pos)
	sc := t.s.scratch()
	defer sc.done()
	sc.list = r.AppendEntitiesIn(sc.list, corner[0]-trialTrackRange, corner[2]-trialTrackRange, corner[0]+trialTrackRange, corner[2]+trialTrackRange)
	kept := t.tracked[:0]
	for _, id := range t.tracked {
		for _, e := range sc.list {
			if e.UniqueID() != id {
				continue
			}
			if o, ok := e.Owner().(*Mob); ok && !o.gone && !o.m.Dead() && e.Position().Sub(corner).LenSqr() <= trialTrackRange*trialTrackRange {
				kept = append(kept, id)
			}
			break
		}
	}
	if len(kept) != len(t.tracked) {
		t.tracked = kept
		r.SaveBlockEntity(pos)
	}
}

// scan is the player scan: Bad Omen becomes Trial Omen, players are registered when
// register is set, and the spawner turns ominous for a Trial Omen player in range. True
// when it turned ominous.
func (t *TrialSpawner) scan(r *world.Region, pos cube.Pos, now int64, register, ominous bool) bool {
	corner := blockVec(pos)
	limit := float32(t.requiredRange) * float32(t.requiredRange)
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
			p.AddEffect(EffectTrialOmen, 0, trialOmenTicks*(amp+1))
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
	needSight := len(t.registered) == 0
	added := false
	for _, e := range sc.list {
		p, ok := t.scanned(e, corner, limit)
		if !ok || t.isRegistered(e.UniqueID()) {
			continue
		}
		if needSight && !t.s.trialSees(r, pos, p.EyePosition(), float32(t.requiredRange)) {
			continue
		}
		t.registered = append(t.registered, e.UniqueID())
		added = true
	}
	if added {
		event := int32(packet.LevelEventParticlesTrialSpawnerDetection)
		if ominous {
			event = packet.LevelEventParticlesTrialSpawnerDetectionCharged
		}
		levelEvent(r, pos, corner, event, int32(len(t.registered))) //nolint:gosec // a handful of players
		t.nextSpawn = max(t.nextSpawn, now+trialFirstSpawnDelay)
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

// isRegistered reports a player in the run.
func (t *TrialSpawner) isRegistered(id int64) bool {
	for _, r := range t.registered {
		if r == id {
			return true
		}
	}
	return false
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
	if len(t.tracked) > 0 {
		corner := blockVec(pos)
		sc := t.s.scratch()
		sc.list = r.AppendEntitiesIn(sc.list, corner[0]-trialTrackRange, corner[2]-trialTrackRange, corner[0]+trialTrackRange, corner[2]+trialTrackRange)
		for _, e := range sc.list {
			o, ok := e.Owner().(*Mob)
			if !ok || o.gone || !t.isTracked(e.UniqueID()) {
				continue
			}
			at := e.Position()
			levelEvent(r, world.BlockAt(at), at, packet.LevelEventParticlesTrialSpawnerSpawning, 1)
			playSound(r, world.BlockAt(at), soundEvent{name: packet.SoundEventTrialSpawnerSpawnMob, pos: at, extra: -1}, nil)
			o.remove(e)
		}
		sc.done()
	}
	t.spawnData = nil
	t.totalSpawned = 0
	t.tracked = t.tracked[:0]
	t.nextSpawn = now + int64(t.ominous.ticksBetween)
	t.rollSpawnData(r, pos, &t.ominous)
	r.SendBlockEntity(pos)
}

// isTracked reports a mob of the run.
func (t *TrialSpawner) isTracked(id int64) bool {
	for _, m := range t.tracked {
		if m == id {
			return true
		}
	}
	return false
}

// tickActive is an active tick: the finish check, a spawn when one is due, and an ominous
// run's item drops.
func (t *TrialSpawner) tickActive(r *world.Region, pos cube.Pos, block uint32, now int64, cfg *trialConfig, ominous bool) {
	total, simultaneous := cfg.limits(len(t.registered))
	if t.totalSpawned >= total && len(t.tracked) == 0 {
		playSound(r, pos, soundEvent{name: packet.SoundEventTrialSpawnerOpenShutter, pos: blockVec(pos), extra: -1}, nil)
		t.cooldownEnd = now + int64(cfg.cooldown)
		t.setBlock(r, pos, block, trialWaitingEject, ominous)
		return
	}
	if ominous && now%trialItemSpawnerInterval == 0 {
		t.dropOminousItem(r, pos, cfg)
	}
	if t.totalSpawned < total && int32(len(t.tracked)) < simultaneous && now >= t.nextSpawn { //nolint:gosec // a handful of mobs
		t.spawnMob(r, pos, now, cfg, ominous)
	}
}

// spawnMob tries one spawn of the current mob; a spot that fails changes nothing, and the
// spawner tries again next tick.
func (t *TrialSpawner) spawnMob(r *world.Region, pos cube.Pos, now int64, cfg *trialConfig, ominous bool) {
	sd := t.spawnData
	if sd == nil {
		return
	}
	s := t.s
	rng := float32(cfg.spawnRange)
	at := mgl32.Vec3{
		float32(pos[0]) + rng*(rand.Float32()-rand.Float32()) + 0.5, //nolint:gosec // gameplay randomness
		float32(pos[1] + rand.IntN(3) - 1),                          //nolint:gosec // gameplay randomness
		float32(pos[2]) + rng*(rand.Float32()-rand.Float32()) + 0.5, //nolint:gosec // gameplay randomness
	}
	b := world.BlockAt(at)
	id, ok := r.Block(b, 0)
	if !ok {
		return
	}
	if sg := s.spawning; sg != nil && sg.blocks.Block(id).Flags&spawn.FlagSolidBlocking != 0 {
		return
	}
	if absInt(b[0]-pos[0])+absInt(b[1]-pos[1])+absInt(b[2]-pos[2]) > int(cfg.spawnRange) {
		return
	}
	if !s.trialSees(r, pos, at, trialSightRange) {
		return
	}
	method, event := definition.InitSpawned, ""
	switch {
	case sd.baby:
		method, event = definition.InitEvent, "minecraft:as_baby"
	case sd.event != "":
		method, event = definition.InitEvent, sd.event
	}
	// Facing yaw 0 and pitch 0, as BDS: the spawner does not turn the mob.
	o, ok := s.newMob(sd.typ, at, 0, method, event)
	if !ok {
		return
	}
	if sd.equipment != "" {
		o.needEquip = false
	}
	o.m.SetPersistent()
	if !o.spawn(r, SpawnSpawner) {
		return
	}
	if sd.equipment != "" {
		o.equipTrial(r, sd)
	}
	t.tracked = append(t.tracked, int64(o.m.ID()))
	data := int32(boolByte(ominous))
	levelEvent(r, b, at, packet.LevelEventParticlesTrialSpawnerSpawning, data)
	playSound(r, b, soundEvent{name: packet.SoundEventTrialSpawnerSpawnMob, pos: at, extra: -1}, nil)
	levelEvent(r, pos, blockVec(pos), packet.LevelEventParticlesTrialSpawnerSpawning, data)
	t.totalSpawned++
	t.nextSpawn = now + int64(cfg.ticksBetween)
	t.rollSpawnData(r, pos, cfg)
}

// rollSpawnData picks the next mob by weight from cfg and shows it.
func (t *TrialSpawner) rollSpawnData(r *world.Region, pos cube.Pos, cfg *trialConfig) {
	var sum int32
	for i := range cfg.mobs {
		sum += cfg.mobs[i].weight
	}
	if sum <= 0 {
		return
	}
	n := rand.Int32N(sum) //nolint:gosec // gameplay randomness
	for i := range cfg.mobs {
		if n -= cfg.mobs[i].weight; n < 0 {
			if t.spawnData != &cfg.mobs[i] {
				t.spawnData = &cfg.mobs[i]
				r.SendBlockEntity(pos)
			}
			return
		}
	}
}

// pickTrialTable picks a table by weight, "" from an empty list.
func pickTrialTable(l []trialTable) string {
	var sum int32
	for _, e := range l {
		sum += e.weight
	}
	if sum <= 0 {
		return ""
	}
	n := rand.Int32N(sum) //nolint:gosec // gameplay randomness
	for _, e := range l {
		if n -= e.weight; n < 0 {
			return e.name
		}
	}
	return ""
}

// ejectReward throws out one roll of the picked table for the last registered player, who
// then leaves the run.
func (t *TrialSpawner) ejectReward(r *world.Region, pos cube.Pos, block uint32, ominous bool) {
	s := t.s
	at := blockVec(pos).Add(mgl32.Vec3{0.5, trialEjectHeight, 0.5})
	if t.selectedLoot != "" && s.entityLoot != nil {
		c := &loot.EntityContext{Random: lootRandom{}, Difficulty: s.Difficulty()}
		for _, d := range s.entityLoot.Roll(t.selectedLoot, c, nil) {
			for _, it := range s.lootStacks(d) {
				s.spawnItemFor(r, it, at, trialEjectVelocity(), 0, 0)
			}
		}
	}
	playSound(r, pos, s.blockSound(packet.SoundEventTrialSpawnerEjectItem, at, block), nil)
	levelEvent(r, pos, blockVec(pos), packet.LevelEventParticlesTrialSpawnerEjecting, int32(boolByte(ominous)))
	t.registered = t.registered[:len(t.registered)-1]
	r.SaveBlockEntity(pos)
}

// trialEjectVelocity is a thrown reward's velocity, as BDS: the same push towards +x and +z,
// a lift, and gaussian noise on each axis.
func trialEjectVelocity() mgl32.Vec3 {
	push := float32((trialEjectSpeedMin + rand.Float64()*trialEjectSpeedSpread) * 0.5) //nolint:gosec // gameplay randomness
	return mgl32.Vec3{
		push + float32(rand.NormFloat64()*trialEjectNoise),           //nolint:gosec // gameplay randomness
		trialEjectLift + float32(rand.NormFloat64()*trialEjectNoise), //nolint:gosec // gameplay randomness
		push + float32(rand.NormFloat64()*trialEjectNoise),           //nolint:gosec // gameplay randomness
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

// equipTrial dresses the mob in its spawn data's gear, with the data's drop chances, as a
// trial spawner's ominous mobs are.
func (m *Mob) equipTrial(r *world.Region, sd *trialMob) {
	s := m.s
	if s.entityLoot == nil {
		return
	}
	for _, d := range s.entityLoot.Roll(sd.equipment, m.lootContext(r), nil) {
		for _, it := range s.lootStacks(d) {
			m.setItem(s.equipSlotFor(it), it)
		}
	}
	for _, c := range sd.drops {
		if slot, ok := mob.EquipSlotByName(c.slot); ok {
			m.items.drop[slot] = c.chance
		}
	}
	m.sendEquipment()
}

// dropOminousItem makes an ominous item spawner over the first registered player, in the
// order they registered, who is alive, not in creative and in range, carrying one item of
// dropOminousItem is an ominous run's item drop, as BDS 1.26.70: when a registered player
// counts, one random coin picks the run's own mobs (if it has any) or the registered players
// as candidates, one candidate that counts is picked at random, and an item spawner goes 2 to
// 5 blocks over its head, holding an item picked by weight from the ominous drop table.
func (t *TrialSpawner) dropOminousItem(r *world.Region, pos cube.Pos, cfg *trialConfig) {
	s := t.s
	if cfg.ominousDrops == "" || s.entityLoot == nil || len(t.registered) == 0 {
		return
	}
	corner := blockVec(pos)
	sc := s.scratch()
	defer sc.done()
	sc.list = r.AppendEntitiesIn(sc.list, corner[0]-trialTrackRange, corner[2]-trialTrackRange, corner[0]+trialTrackRange, corner[2]+trialTrackRange)
	anyPlayer := false
	for _, id := range t.registered {
		if _, ok := t.dropTarget(sc.list, id, pos); ok {
			anyPlayer = true
			break
		}
	}
	if !anyPlayer {
		return
	}
	ids := t.registered
	if rand.IntN(2) == 0 && len(t.tracked) > 0 { //nolint:gosec // gameplay randomness
		ids = t.tracked
	}
	var head mgl32.Vec3
	n := 0
	for _, id := range ids {
		if at, ok := t.dropTarget(sc.list, id, pos); ok {
			if n++; rand.IntN(n) == 0 { //nolint:gosec // gameplay randomness
				head = at
			}
		}
	}
	if n == 0 {
		return
	}
	at, ok := s.ominousSpot(r, head)
	if !ok {
		return
	}
	item, ok := s.ominousDrop(cfg.ominousDrops)
	if !ok {
		return
	}
	s.spawnOminousItemSpawner(r, at, item)
	levelEvent(r, pos, corner, packet.LevelEventParticlesTrialSpawnerSpawning, 1)
}

// dropTarget is the head of the entity id among list when it can have an item dropped over
// it: alive, not creative or spectating, its feet within the spawner's range.
func (t *TrialSpawner) dropTarget(list []*world.Entity, id int64, pos cube.Pos) (mgl32.Vec3, bool) {
	for _, e := range list {
		if e.UniqueID() != id {
			continue
		}
		switch o := e.Owner().(type) {
		case *Player:
			if o.entity == nil || o.dead() || o.creative() || o.spectating() {
				return mgl32.Vec3{}, false
			}
			feet := o.feet()
			return feet.Add(mgl32.Vec3{0, trialPlayerHead, 0}), trialDropInRange(feet, pos, t.requiredRange)
		case *Mob:
			if o.gone || o.m.Dead() {
				return mgl32.Vec3{}, false
			}
			feet := e.Position()
			_, h := o.m.Size()
			return feet.Add(mgl32.Vec3{0, float32(h) * trialMobHead, 0}), trialDropInRange(feet, pos, t.requiredRange)
		}
		return mgl32.Vec3{}, false
	}
	return mgl32.Vec3{}, false
}

// ominousDrop rolls the table and picks one of the rolled stacks by weight; every entry of
// the vanilla table has weight 1, so each rolled stack is as likely.
func (s *Host) ominousDrop(table string) (ItemStack, bool) {
	c := &loot.EntityContext{Random: lootRandom{}, Difficulty: s.Difficulty()}
	var item ItemStack
	n := 0
	for _, d := range s.entityLoot.Roll(table, c, nil) {
		for _, it := range s.lootStacks(d) {
			if n++; rand.IntN(n) == 0 { //nolint:gosec // gameplay randomness
				item = it
			}
		}
	}
	return item, !item.Empty()
}

// trialDropInRange reports an entity with its feet at feet close enough to the spawner at
// pos for an ominous item drop: nearer the middle of the block than rng, as BDS measures it.
func trialDropInRange(feet mgl32.Vec3, pos cube.Pos, rng int32) bool {
	d := feet.Sub(blockVec(pos).Add(mgl32.Vec3{0.5, 0.5, 0.5}))
	return d.LenSqr() < float32(rng*rng)
}

// ominousSpot is where an ominous item spawner goes over head, as BDS 1.26.70: 2 to 5
// blocks straight up when nothing is in the way, else the middle of the block under the
// first block hit; false when that is head's own block or has a collision box.
func (s *Host) ominousSpot(r *world.Region, head mgl32.Vec3) (mgl32.Vec3, bool) {
	up := head.Add(mgl32.Vec3{0, float32(rand.IntN(4) + 2), 0}) //nolint:gosec // gameplay randomness
	_, hit, _, _, ok := s.clipBlocks(r, head, up)
	if !ok {
		return up, true
	}
	below := hit.Side(cube.FaceDown)
	if below == world.BlockAt(head) {
		return mgl32.Vec3{}, false
	}
	if b, ok := r.Block(below, 0); !ok || len(s.shapes().At(r, below, b)) > 0 {
		return mgl32.Vec3{}, false
	}
	return blockCenter(below), true
}
