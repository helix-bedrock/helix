package player

import (
	"slices"
	"strings"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"

	"github.com/helix-bedrock/helix/world"
)

// Facts for the client's achievements: what BDS tells a player's client in an Event packet about
// a kill, a death, a portal and so on, which the client turns into achievement progress. BDS
// sends them whatever the achievements setting and the game mode say, and so does Helix.

const (
	// noActorType is the actor type BDS names when there is no projectile or killer.
	noActorType = 1
	// playerActorType is a player's actor type, whose low byte is not its runtime ID.
	playerActorType = 319
	// noVariant is the variant BDS names for a death without a killer.
	noVariant = -1
	// noTradeTier is the trade tier BDS names for a killed mob that does not trade.
	noTradeTier = -1
	// useMethodOpenedVault is the use method of a key put in a vault.
	useMethodOpenedVault = 16
	// doubleSlabPart is what the name of a double copper slab has more than its single slab's.
	doubleSlabPart = "double_"
)

// sendFactFrom is sendFact from the region r that runs: a player in another region, or none, is
// told at its next tick. Runs: any region.
func (p *Player) sendFactFrom(r *world.Region, ev protocol.Event) {
	e := p.entity
	if e == nil {
		return
	}
	if r != nil && e.Region() == r {
		p.sendFact(ev)
		return
	}
	p.Run(func(p *Player) { p.sendFact(ev) })
}

// actorTypeOf is BDS's actor type of the entity type named name: its runtime ID with the bits of
// the categories it belongs to, noActorType for an unknown name.
func (s *Host) actorTypeOf(name string) int32 {
	if name == entityname.Player {
		return playerActorType
	}
	t, ok := s.reg.EntityTypes.ByName(name)
	if !ok {
		return noActorType
	}
	return actorCategories(t.RuntimeID) | t.RuntimeID
}

// actorCategories is the category bits BDS 1.26.70's actor types carry above the runtime ID id.
func actorCategories(id int32) int32 { //nolint:cyclop // one case per set of bits
	switch id {
	case 51, 56, 61, 62, 122, 123, 127, 134:
		return 0x100
	case 20, 21, 118, 148, 153:
		return 0x300
	case 33, 37, 38, 41, 42, 43, 45, 49, 50, 53, 54, 57, 59, 104, 105, 114, 120, 131, 140, 146:
		return 0xb00
	case 10, 11, 12, 13, 16, 18, 28, 29, 74, 113, 121, 124, 125, 128, 130, 132, 138, 139, 142, 147, 157:
		return 0x1300
	case 17, 31, 108, 109, 111, 112, 129, 133, 149:
		return 0x2300
	case 14, 22, 30, 75:
		return 0x5300
	case 19:
		return 0x8100
	case 36, 52, 58, 126:
		return 0x10b00
	case 152:
		return 0x11300
	case 150:
		return 0x12300
	case 32, 44, 47, 110, 116, 155:
		return 0x30b00
	case 35, 39, 40, 55:
		return 0x40b00
	case 84, 96, 97, 98, 99, 100:
		return 0x80000
	case 34, 46, 48, 144, 151:
		return 0x110b00
	case 23, 24, 25:
		return 0x205300
	case 26, 27:
		return 0x215300
	case 68, 76, 79, 81, 82, 85, 86, 87, 89, 91, 94, 101, 102, 103, 106, 141, 143, 156:
		return 0x400000
	case 73, 80:
		return 0xc00000
	case 15, 115:
		return 0x1000300
	}
	return 0
}

// killFact tells the player who gets the credit for the mob's death what killed it, as BDS does
// when an entity dealt the last damage: by is that entity (the shooter of a projectile), cause
// its damage cause. Runs: the mob's region.
func (m *Mob) killFact(r *world.Region, by int64, cause DamageCause) {
	p := m.killer()
	if p == nil || by == int64(behavior.NoID) {
		return
	}
	ev := &protocol.MobKilledEvent{
		KillerEntityUniqueID: by,
		VictimEntityUniqueID: m.entity.UniqueID(),
		KillerEntityType:     noActorType,
		EntityDamageCause:    int32(cause),
		VillagerTradeTier:    noTradeTier,
	}
	if m.struckBy != "" {
		ev.KillerEntityType = m.s.actorTypeOf(m.struckBy)
	}
	p.sendFactFrom(r, ev)
}

// joinBossParty counts p to the players who fought the boss, whom BDS tells of its death. Any
// other mob keeps none.
func (m *Mob) joinBossParty(p *Player) {
	if p == nil || m.wither == nil && m.m.Type() != entityname.EnderDragon || slices.Contains(m.party, p) {
		return
	}
	m.party = append(m.party, p)
}

// bossFact tells everyone who hurt the boss of its death, as BDS does the moment its health is
// used up, before the wither's or the dragon's long death. Runs: the boss's region.
func (m *Mob) bossFact(r *world.Region) {
	t, _ := m.s.reg.EntityTypes.ByName(m.m.Type())
	for _, p := range m.party {
		p.sendFactFrom(r, &protocol.BossKilledEvent{
			BossEntityUniqueID:    m.entity.UniqueID(),
			PlayerPartySize:       int32(len(m.party)), //nolint:gosec // players
			InteractionEntityType: t.RuntimeID,
		})
	}
	m.party = nil
}

// deathFact tells the player's client what src, which killed it, was. Helix has no raids, so none
// is ever named. Runs: the player's region.
func (p *Player) deathFact(src DamageSource) {
	ev := &protocol.PlayerDiedEvent{
		AttackerEntityID: noActorType, AttackerVariant: noVariant, EntityDamageCause: int32(src.Cause),
	}
	switch {
	case src.Projectile != "":
		ev.AttackerEntityID, ev.AttackerVariant = p.s.actorTypeOf(src.Projectile), 0
	case src.Attacker != nil:
		ev.AttackerEntityID, ev.AttackerVariant = playerActorType, 0
	case src.By != nil:
		ev.AttackerEntityID, ev.AttackerVariant = p.s.actorTypeOf(src.By.m.Type()), src.By.m.Variant()
	case src.Mob != "":
		ev.AttackerEntityID = p.s.actorTypeOf(src.Mob)
	}
	p.sendFact(ev)
}

// sendLastHurtBy tells the player's client what type of entity hurt it, as BDS does for every hit
// by an entity that no shield stops, a hit that then does nothing included. The client counts the
// rise of a player last hurt by a shulker (GreatView) from it. Runs: the player's region.
func (p *Player) sendLastHurtBy(src DamageSource) {
	if name := src.hurtBy(); name != "" {
		p.send(&packet.SetLastHurtBy{EntityType: p.s.actorTypeOf(name)})
	}
}

// hurtBy is the type of the entity a source's damage comes from: the shooter of a projectile, or
// the projectile if nobody shot it; empty for damage no entity did.
func (src *DamageSource) hurtBy() string {
	switch {
	case src.Attacker != nil:
		return entityname.Player
	case src.Mob != "":
		return src.Mob
	}
	return src.Projectile
}

// waxFact tells the player's client that it put wax on or took wax off block, a copper block as it
// was before. A double slab counts as its single slab, as in BDS.
func (p *Player) waxFact(r *world.Region, block uint32) {
	name := strings.Replace(p.s.reg.Blocks.Name(block), doubleSlabPart, "", 1)
	it, ok := p.s.reg.Items.ByName(name)
	if !ok {
		return
	}
	p.sendFactFrom(r, &protocol.WaxedOrUnwaxedCopperEvent{CopperBlockID: blockIDOfItem(it.ID)})
}

// firstItemBlock is one more than the last block ID that is an item ID as it is: block 256 is
// item -1, 257 is -2 and so on.
const firstItemBlock = 255

// blockIDOfItem is the block ID of the block whose item ID is id.
func blockIDOfItem(id int16) int32 {
	if id < 0 {
		return firstItemBlock - int32(id)
	}
	return int32(id)
}

// projectileFacts tells the player by, who sent the projectile named name, that it hit a target
// that gave power (0 for no target), or rang a bell (rang). r is the region that runs.
func (s *Host) projectileFacts(r *world.Region, by *Player, name string, power int32, rang bool) {
	if by == nil {
		return
	}
	if power > 0 {
		by.sendFactFrom(r, &protocol.TargetBlockHitEvent{RedstoneLevel: power})
	}
	if !rang {
		return
	}
	if it, ok := s.reg.Items.ByName(bellItem(name)); ok {
		by.sendFactFrom(r, &protocol.BellUsedEvent{ItemID: it.ID})
	}
}

// bellItem is the item BDS names for a bell rung by the projectile named name, empty for the
// projectiles it tells nobody of.
func bellItem(name string) string {
	switch name {
	case nameArrow:
		return itemname.Arrow
	case nameSnowball:
		return itemname.Snowball
	case entityname.Egg:
		return itemname.Egg
	case entityname.EnderPearl:
		return itemname.EnderPearl
	case entityname.ThrownTrident:
		return itemname.Trident
	case entityname.XpBottle:
		return itemname.ExperienceBottle
	case entityname.SplashPotion:
		return itemname.SplashPotion
	case entityname.LingeringPotion:
		return itemname.LingeringPotion
	}
	return ""
}
