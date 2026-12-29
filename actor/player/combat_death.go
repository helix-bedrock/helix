package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// DieFunc runs when the player's health reaches 0.
type DieFunc func(p *Player, src DamageSource)

// RespawnFunc brings a dead player back at pos, its eye position.
type RespawnFunc func(p *Player, pos mgl32.Vec3)

// Where a player is on BDS's way from dying to respawning.
const (
	// respawnNone is a player who is alive.
	respawnNone = iota
	// respawnStart tells the client on the next tick that a spawn is being
	// looked for.
	respawnStart
	// respawnWaitClient waits for the client's ready Respawn, sent when the
	// player presses the button on the death screen.
	respawnWaitClient
	// respawnFind picks the spawn and tells the client.
	respawnFind
	// respawnWaitAction waits for the client's respawn PlayerAction.
	respawnWaitAction
)

// dead reports whether the player has no health left.
func (p *Player) dead() bool { return p.Health() <= 0 }

// vanillaDie is BDS's player death: without keepinventory, vanishing items
// go, then armour, offhand, the cursor and the inventory are thrown at random;
// the entity_die game event (for sculk catalysts and sensors), the wither rose of a wither's kill,
// the death event, the death
// info and the death message follow, and the
// respawn sequence starts. What the DeathEvent changed of the message and the
// items kept holds. The experience follows later (combat_deathxp.go).
func vanillaDie(p *Player, src DamageSource) {
	d := p.deathChoice(src)
	p.stopOnDeath()
	p.recordDeath()
	if !d.keep {
		p.dropAllOnDeath()
	}
	if p.entity != nil {
		p.stopCrack(p.entity.Region())
		p.postDeathEvent(p.entity.Region())
		p.s.witherRose(p.entity.Region(), p.feet(), src.dealer())
	}
	p.brk = breakState{}
	p.move.fall = 0
	p.announceDeath(d)
	p.oweDeathXP(d.keep)
	p.respawn = respawnStart
	p.flush()
}

// stopOnDeath ends everything the dying player was doing: sleeping, using an item,
// blocking, burning, looking in a chest and holding leashes.
func (p *Player) stopOnDeath() {
	p.StopSleeping()
	p.stopUsing()
	p.lowerShield()
	p.hurt = hurtState{}
	p.Extinguish()
	p.leaveChest(p.entity.Region(), true)
	p.dropLeashes(p.entity.Region())
	p.dropShoulderRiders()
}

// announceDeath shows those who see the player its death, and sends the player its
// death screen and, with showdeathmessages, everyone the death message of d.
func (p *Player) announceDeath(d deathChoice) {
	if r := p.entity.Region(); r != nil {
		r.Broadcast(p.eyeBlock(), actorEvent(p.runtimeID, packet.ActorEventDeath), nil)
	}
	if d.message == "" {
		return
	}
	p.send(&packet.DeathInfo{Cause: d.message, Messages: d.params})
	if p.s.rules().ShowDeathMessages {
		text := &packet.Text{TextType: packet.TextTypeTranslation, NeedsTranslation: true, Message: d.message, Parameters: d.params}
		p.send(text)
		p.broadcast(text)
	}
}

// deathFallHigh is the fall distance above which BDS says the player fell from a high place.
const deathFallHigh = 5

// deathMessage is the translation key BDS picks for a cause; fall is how far the player had
// fallen.
func deathMessage(src DamageSource, fall float32) string {
	if key, ok := projectileMessages[src.Projectile]; ok && (src.Attacker != nil || src.Name != "") {
		return key
	}
	switch src.Cause {
	case DamageFall:
		if fall > deathFallHigh {
			return messagekey.DeathFellAccidentGeneric
		}
		return messagekey.DeathAttackFall
	case DamageEntityExplosion:
		if src.Attacker != nil || src.Name != "" {
			return messagekey.DeathAttackExplosionPlayer
		}
		return messagekey.DeathAttackExplosion
	case DamageEntityAttack, causeProjectile:
		if src.Attacker != nil && src.Smash {
			return messagekey.DeathAttackMaceSmashPlayer
		}
		if src.Attacker != nil {
			return messagekey.DeathAttackPlayer
		}
		if src.Name != "" {
			return messagekey.DeathAttackMob
		}
	case DamageMagic:
		if src.Attacker != nil || src.Name != "" {
			return messagekey.DeathAttackIndirectMagic
		}
	case DamageStarve:
		return messagekey.DeathAttackStarve
	case DamageFire:
		return messagekey.DeathAttackInFire
	case DamageFireTick:
		return messagekey.DeathAttackOnFire
	case DamageLava:
		return messagekey.DeathAttackLava
	case DamageContact:
		if src.Block == blockname.SweetBerryBush {
			return messagekey.DeathAttackSweetBerry
		}
		if src.Block == blockname.Cactus {
			return messagekey.DeathAttackCactus
		}
	case DamageMagma:
		if src.Block != "" {
			return messagekey.DeathAttackMagma
		}
	}
	if src.Attacker != nil || src.Name != "" {
		switch src.Cause {
		case causeThorns:
			return messagekey.DeathAttackThorns
		case DamageSonicBoom:
			return messagekey.DeathAttackSonicBoomPlayer
		}
	}
	return worldDeathMessage(src.Cause)
}

// projectileMessages are the keys of the projectiles that have one of their own when someone
// shot them. Any other projectile kills as its shooter does with its hands.
var projectileMessages = map[string]string{
	entityname.Arrow:          "death.attack.arrow",
	entityname.ThrownTrident:  "death.attack.trident",
	entityname.ShulkerBullet:  "death.attack.bullet",
	entityname.SmallFireball:  "death.attack.fireball",
	entityname.DragonFireball: "death.attack.fireball",
	entityname.LlamaSpit:      "death.attack.spit",
}

// deathWeapon is the named item the one behind src killed p with, as the death message shows
// it. It is empty for an item without a name, for a cause whose message names no item, and
// for a shooter who is in another region by now.
func deathWeapon(p *Player, src DamageSource) string {
	if src.Cause != DamageEntityAttack && src.Cause != causeProjectile || projectileMessages[src.Projectile] != "" {
		return ""
	}
	var by *world.Entity
	var held ItemStack
	switch {
	case src.Attacker != nil:
		by = src.Attacker.entity
	case src.By != nil:
		by = src.By.entity
	}
	if by == nil || p.entity == nil || by.Region() == nil || by.Region() != p.entity.Region() {
		return ""
	}
	if src.Attacker != nil {
		held = src.Attacker.Held()
	} else {
		held = src.By.items.stacks[mob.EquipMainhand]
	}
	return hoverName(held)
}

// hoverName is a named item's name as BDS writes it into a message: slanted, in the colour of
// its rarity, with the formatting ended behind it. It is empty for an item without a name.
// An enchantment makes a common item rare; items that are rare by themselves count as common
// here, for Helix has no list of them.
func hoverName(s ItemStack) string {
	name := s.CustomName()
	if s.Empty() || name == "" {
		return ""
	}
	colour := "§f"
	if _, ok := s.Tag[nbtkey.Ench]; ok {
		colour = "§b"
	}
	return "§o" + colour + name + "§r"
}

// worldDeathMessage is the key for a cause with no actor behind it.
func worldDeathMessage(c DamageCause) string {
	switch c {
	case DamageSuffocation:
		return messagekey.DeathAttackInWall
	case DamageDrowning:
		return messagekey.DeathAttackDrown
	case DamageBlockExplosion:
		return messagekey.DeathAttackExplosionByBed
	case DamageVoid:
		return messagekey.DeathAttackOutOfWorld
	case DamageMagic:
		return messagekey.DeathAttackMagic
	case DamageWither:
		return messagekey.DeathAttackWither
	case causeAnvil:
		return messagekey.DeathAttackAnvil
	case DamageFlyIntoWall:
		return messagekey.DeathAttackFlyIntoWall
	case DamageFireworks:
		return messagekey.DeathAttackFireworks
	case DamageLightning:
		return messagekey.DeathAttackLightningBolt
	case DamageFreezing:
		return messagekey.DeathAttackFreeze
	case causeStalactite:
		return messagekey.DeathAttackStalactite
	case causeStalagmite:
		return messagekey.DeathAttackStalagmite
	case DamageSonicBoom:
		return messagekey.DeathAttackSonicBoom
	}
	return messagekey.DeathAttackGeneric
}

// actorLocName is how BDS names an actor of typ in a death message: a translation of its type.
func actorLocName(typ string) string {
	return "%entity." + identifier.Short(typ) + ".name"
}

// displayName is the mob's name in a death message.
func (m *Mob) displayName() string {
	if n := m.m.NameTag(); n != "" {
		return n
	}
	return actorLocName(m.m.Type())
}

// noSlot is no slot of a container.
const noSlot = -1

// dropAllOnDeath empties the player's containers in BDS's order and sends
// the client the result. The held item falls from the hand, the rest is thrown any way.
func (p *Player) dropAllOnDeath() {
	inv := &p.inventory
	p.dropSlots(inv.armor[:], noSlot)
	p.dropSlots(inv.offhand[:], noSlot)
	p.dropSlots(inv.ui[cursorSlot:cursorSlot+1], noSlot)
	p.dropSlots(inv.main[:], p.HeldSlot())
	p.sendOwnItems()
	p.sendEquipment()
}

// dropSlots throws out the stacks in slots, the one at held from the hand. Those kept on death
// stay, whatever else they are, and those with the curse of vanishing are gone, worn or held in
// the off hand too: measured on BDS 1.26.70.
func (p *Player) dropSlots(slots []ItemStack, held int) {
	for i := range slots {
		s := slots[i]
		if s.Empty() || s.KeptOnDeath() {
			continue
		}
		way := DropAnyWay
		if i == held {
			way = DropFromHand
		}
		// A drop that was refused stays in its slot, so no item is lost.
		if p.s.game.itemHas(s, func(e *Enchantment) bool { return e.VanishesOnDeath }) || p.s.game.sys.DropItem(p, s, way) {
			slots[i] = ItemStack{}
		}
	}
}

// tickRespawn moves the respawn sequence on, once a tick. A player who comes back in another
// dimension goes there first (combat_respawncross.go). With a bed or anchor in the player's
// dimension it first waits, as BDS does, until that point's chunks are loaded in the player's
// region (see spawnChunkWait); else it picks a safe place around the world spawn.
func (p *Player) tickRespawn() {
	switch p.respawn {
	case respawnStart:
		p.send(&packet.Respawn{Position: p.entity.Position(), State: packet.RespawnStateSearchingForSpawn})
		p.respawn = respawnWaitClient
	case respawnFind:
		if p.moving != nil || p.portal.arrival != nil {
			return
		}
		if p.respawnAt.Dimension == nil {
			to, known := p.respawnTarget()
			if !known {
				return
			}
			if to != p.dim {
				p.crossDead(to)
				return
			}
		}
		if at, wait := p.spawnChunkWait(); wait {
			p.moveZones(at)
			return
		}
		if _, ok := p.anchorSpot(); !ok && p.spawn.anchored() && p.respawnAt.Dimension == nil {
			// It broke since it was looked at: the player comes back without it.
			p.forgetAnchor()
			p.flush()
			return
		}
		// As BDS: the search runs now, before ReadyToSpawn, and that packet carries its
		// result. The client puts itself there and the respawn action keeps it there; BDS
		// sends no move after it. The column top is only the Searching packet's area.
		spawn := p.setRespawn(p.respawnPoint())
		shown := spawn
		if p.respawnAt.Dimension == nil {
			shown = p.respawnShown(spawn)
		}
		p.respawnPos = spawn
		p.moveZones(spawn)
		p.send(&packet.Respawn{Position: shown, State: packet.RespawnStateSearchingForSpawn},
			&packet.Respawn{Position: spawn, State: packet.RespawnStateReadyToSpawn})
		p.respawn = respawnWaitAction
	default:
		return
	}
	p.flush()
}

// spawnChunkWait reports whether the respawn must wait for chunks, and where to centre the
// player's chunk zones meanwhile. BDS's respawn retries each tick, with no time limit and no
// fallback, until the chunk at the saved stand position of the player's bed or anchor is
// loaded, asking for it, and only then checks the bed; Helix also waits for the block's own
// chunk, so an unloaded block is never taken for a missing one. A bed found gone is forgotten
// here, with BDS's message, and the overworld respawn then waits for the world spawn's chunk
// to search around it. A point in another region is reached by centring the zones on it: the
// region that owns it takes the player over and loads it.
func (p *Player) spawnChunkWait() (mgl32.Vec3, bool) {
	if p.entity == nil {
		return mgl32.Vec3{}, false
	}
	r := p.entity.Region()
	loaded := func(pos cube.Pos) bool {
		if r == nil {
			return false
		}
		_, ok := r.Block(pos, 0)
		return ok
	}
	sp := p.spawn
	if sp.forced() {
		// A point in another dimension is waited for once the player is there.
		if p.respawnDimension() == p.dim && !loaded(sp.stand) {
			return p.forcedEyes(), true
		}
		return mgl32.Vec3{}, false
	}
	if sp.set && ((sp.dim == spawnOverworld && p.dim == p.s.overworld) || (sp.dim == spawnNether && p.s.nether != nil && p.dim == p.s.nether)) {
		if !loaded(sp.stand) || !loaded(sp.pos) {
			return positionIn(sp.stand), true
		}
		if sp.dim == spawnNether {
			return mgl32.Vec3{}, false
		}
		if _, ok := p.bedRespawn(r); ok {
			return mgl32.Vec3{}, false
		}
	}
	if p.dim != p.s.overworld {
		return mgl32.Vec3{}, false
	}
	eyes, at := p.worldSpawn()
	if loaded(cube.Pos{int(at[0]), int(at[1]), int(at[2])}) {
		return mgl32.Vec3{}, false
	}
	return eyes, true
}

// handleRespawn is vanilla's Respawn handler: the client saying it is ready
// lets the sequence go on, as BDS checks the runtime ID.
func handleRespawn(p *Player, pk *packet.Respawn) {
	if pk.State == packet.RespawnStateClientReadyToSpawn && pk.EntityRuntimeID == p.runtimeID && p.respawn == respawnWaitClient {
		p.decideRespawn()
		p.respawn = respawnFind
	}
}

// handlePlayerAction is vanilla's PlayerAction handler. Only the respawn is
// built: BDS takes it from a dead player whose spawn was found.
func handlePlayerAction(p *Player, pk *packet.PlayerAction) {
	if pk.ActionType == protocol.PlayerActionDimensionChangeDone {
		p.portal.changing = false
		return
	}
	if pk.ActionType == protocol.PlayerActionStopSleeping && pk.EntityRuntimeID == p.runtimeID {
		p.StopSleeping()
		return
	}
	if pk.ActionType != protocol.PlayerActionRespawn || pk.EntityRuntimeID != p.runtimeID || p.respawn != respawnWaitAction || !p.dead() {
		return
	}
	if p.respawnSet() {
		return
	}
	p.useAnchorCharge()
	p.s.game.sys.Respawn(p, p.respawnPos)
}

// respawnPoint is where a dead player comes back: at its forced point, beside its anchor when
// it is in the anchor's Nether, beside its bed, else a safe place around the world spawn.
func (p *Player) respawnPoint() mgl32.Vec3 {
	if p.spawn.forced() && p.respawnDimension() == p.dim {
		return p.forcedRespawn(p.entity.Region())
	}
	if at, ok := p.anchorSpot(); ok {
		return at
	}
	if at, ok := p.bedRespawn(p.entity.Region()); ok {
		return at
	}
	return p.worldRespawn(p.entity.Region())
}

// respawnShown is the area BDS's respawn sequence sends in its Searching packet for a bed
// spawn, before the ReadyToSpawn one with the place found: the saved spawn position
// (SpawnX/Z) raised to the top of its column, solid blocks, water and leaves counted. For a
// forced point and an anchor it is the point's own coordinates, as measured on BDS 1.26.70.
// Without a bed spawn, or with the column not loaded here, it is found, the place found.
func (p *Player) respawnShown(found mgl32.Vec3) mgl32.Vec3 {
	r := p.entity.Region()
	if (p.spawn.forced() || p.spawn.anchored()) && p.respawnDimension() == p.dim {
		return cornerOf(p.spawn.stand)
	}
	if !p.spawn.set || p.spawn.dim != spawnOverworld || p.dim != p.s.overworld || r == nil {
		return found
	}
	stand := p.spawn.stand
	q := p.s.respawnSearch(r, stand)
	top, ok := q.Surface(stand[0], stand[2])
	if !ok {
		return found
	}
	return positionIn(cube.Pos{stand[0], top, stand[2]})
}

// vanillaRespawn is BDS's respawn as far as built: the body resets, the
// player moves to the spawn, is told its health, and those who see it get
// the spawn-alive event. Which attributes BDS resets is a first reading:
// health, hunger, saturation and exhaustion to their defaults, effects gone.
func vanillaRespawn(p *Player, pos mgl32.Vec3) {
	p.dropDeathXP(p.entity.Region())
	p.respawn = respawnNone
	p.sleep.sinceRest.Store(restedTicks)
	p.resetBody()
	p.s.handlers.movement(p, moveTo(pos, p.entity.Rotation(), p.entity.Tick()))
	// The players who saw it die still hold a dead body: lying down, its name at its feet and
	// its box off, gone once their death animation ends. A fresh spawn brings it back alive.
	p.entity.Respawn()
	p.send(&packet.SetHealth{Health: int32(p.Health())})
	if r := p.entity.Region(); r != nil {
		r.Broadcast(p.eyeBlock(), actorEvent(p.runtimeID, packet.ActorEventSpawnAlive), nil)
	}
	p.flush()
}

// resetBody gives a respawning player a fresh body: effects gone, health, hunger,
// saturation and exhaustion at their defaults, and no movement or eating state.
func (p *Player) resetBody() {
	p.ClearEffects()
	p.setAttributes(attrHealth, p.attributes.maximum(attrHealth), attrHunger, p.attributes.maximum(attrHunger),
		attrSaturation, playerAttributes[attrSaturation].def, attrExhaustion, playerAttributes[attrExhaustion].def)
	p.move = moveState{}
	p.food = foodState{}
}

// A player's death experience, from the player entity's experience_reward on_death:
// Math.Min(query.player_level * 7, 100).
const (
	playerDeathXPPerLevel = 7
	playerDeathXPMax      = 100
)

// deathXP is the experience a dead player has yet to drop.
type deathXP struct {
	// owed is set from the death until the orbs are dropped.
	owed bool
	// ticks counts the player's ticks since it died.
	ticks int32
}

// deathExperience is the experience the player's death is worth at its level.
func (p *Player) deathExperience() int32 {
	return min(p.Level()*playerDeathXPPerLevel, playerDeathXPMax)
}

// oweDeathXP starts the wait for the dying player's experience to drop. With keep it keeps it.
func (p *Player) oweDeathXP(keep bool) { p.deathXP = deathXP{owed: !keep} }

// playerDeathXPTicks is how long after its death a player's experience drops, as measured on
// BDS: a tick sooner than a mob's (mob.DeathTicks).
const playerDeathXPTicks = 20

// tickDeathXP drops the dead player's experience once it has been dead for playerDeathXPTicks.
// Runs: the player's region, once a tick.
func (p *Player) tickDeathXP() {
	if !p.deathXP.owed {
		return
	}
	if p.deathXP.ticks++; p.deathXP.ticks >= playerDeathXPTicks {
		p.dropDeathXP(p.entity.Region())
	}
}

// dropDeathXP takes the levels of a dead player and drops what its death is worth as orbs where
// it died, unless a sculk catalyst took the death. It does nothing without a death that still owes
// them, so one death never drops twice: not when the player respawns or leaves before its time,
// nor when it comes back dead. BDS shows the old level until the respawn; Helix takes it with the
// drop, so it is saved without what lies on the ground. Runs: r's region.
func (p *Player) dropDeathXP(r *world.Region) {
	if !p.deathXP.owed || r == nil {
		return
	}
	p.deathXP = deathXP{}
	if !p.sculkTaken {
		p.s.SpawnExperience(r, p.entity.Position(), p.deathExperience())
	}
	p.SetLevel(0, 0)
	p.flush()
}

// BDS 1.26.60 keeps where a player last died in its synched actor data
// (keys 127 position, 128 dimension, 129 has died),
// which is what the client's recovery compass points to, and saves it in the player's data
// only once the player has died.
const (
	tagDeathX         = "DeathPositionX"
	tagDeathY         = "DeathPositionY"
	tagDeathZ         = "DeathPositionZ"
	tagDeathDimension = "DeathDimension"
	tagHasDiedBefore  = "HasDiedBefore"
)

// lastDeath is where and in which dimension the player last died.
type lastDeath struct {
	pos       cube.Pos
	dimension int32
	died      bool
}

// LastDeath is where the player last died and the dimension's ID; false if it never has.
// Runs: the player's region.
func (p *Player) LastDeath() (cube.Pos, int32, bool) {
	d := p.death
	return d.pos, d.dimension, d.died
}

// SetLastDeath changes where the player last died, which its recovery compass points to.
// Runs: the player's region.
func (p *Player) SetLastDeath(pos cube.Pos, dimension int32) {
	p.death = lastDeath{pos: pos, dimension: dimension, died: true}
	p.send(actorData(p.runtimeID, p.deathMetadata()))
}

// recordDeath keeps where the player is dying.
func (p *Player) recordDeath() {
	p.SetLastDeath(p.eyeBlock(), p.s.dimensionID(p.dim))
}

// deathMetadata is the death position as synched actor data.
func (p *Player) deathMetadata() protocol.EntityMetadata {
	d := p.death
	return protocol.EntityMetadata{
		protocol.EntityDataKeyPlayerLastDeathPosition:  protocol.BlockPos{int32(d.pos[0]), int32(d.pos[1]), int32(d.pos[2])}, //nolint:gosec // block coordinates fit int32
		protocol.EntityDataKeyPlayerLastDeathDimension: d.dimension,
		protocol.EntityDataKeyPlayerHasDied:            nbtnum.Bool(d.died),
	}
}

// loadDeath reads the saved death position: all four numbers or none.
func (p *Player) loadDeath(data map[string]any) {
	x, okX := data[tagDeathX].(int32)
	y, okY := data[tagDeathY].(int32)
	z, okZ := data[tagDeathZ].(int32)
	dim, okD := data[tagDeathDimension].(int32)
	if okX && okY && okZ && okD {
		p.death = lastDeath{pos: cube.Pos{int(x), int(y), int(z)}, dimension: dim, died: true}
	}
}

// saveDeath writes it as BDS does, only for a player who has died.
func (p *Player) saveDeath(data map[string]any) {
	d := p.death
	if !d.died {
		return
	}
	data[tagDeathX], data[tagDeathY], data[tagDeathZ] = int32(d.pos[0]), int32(d.pos[1]), int32(d.pos[2]) //nolint:gosec // block coordinates fit int32
	data[tagDeathDimension] = d.dimension
	data[tagHasDiedBefore] = uint8(1)
}
