package player

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// Potions as BDS has them, from helix-data: a potion item's meta is its ID. Drinking is PotionItem: 32 ticks of use, then the finish.
// Splash and lingering potions are thrown as snowballs are and do
// their work in their projectile's on hit subcomponents: thrown_potion_effect,
// spawn_aoe_cloud and douse_fire.

const (
	nameSplashPotion    = itemname.SplashPotion
	nameLingeringPotion = itemname.LingeringPotion

	// potionUseTicks is how long drinking takes, the potion item's use duration.
	potionUseTicks = 32
	// potionWater is the water bottle's ID.
	potionWater = 0

	// splashDurationScale is what a splash keeps of an effect's duration, BDS's 0.75,
	// before the distance scale.
	splashDurationScale = 0.75
	// splashMinTicks is the shortest splashed effect given: BDS gives none of 20 ticks or less.
	splashMinTicks = 20
	// splashItemParticles is how many item crack particles a splash shows.
	splashItemParticles = 5
	// particleIconCrack is BDS's item crack particle, the data's low bits with the item ID.
	particleIconCrack = 14
)

// Potion is a kind of potion: its ID is the potion item's meta, and its effects are given at
// these durations when drunk.
type Potion struct {
	ID int32
	// Name is BDS's name, as in its translation keys.
	Name    string
	Effects []ActiveEffect
}

// RegisterPotion adds a potion or replaces the one with its ID.
func (s *Setup) RegisterPotion(p Potion) error {
	if s.h.frozen {
		return registry.ErrFrozen
	}
	if old, ok := s.Potion(p.ID); ok {
		s.h.log.Info("potion replaced", "name", p.Name, "was", old.Name, "by", s.owner)
	}
	setEntry(s.h.game.potions, s.by(), p.ID, p)
	return nil
}

// Potion returns the registered potion with id as it is so far.
func (s *Setup) Potion(id int32) (Potion, bool) {
	p, ok := s.h.game.potions.Get()[id]
	if !ok {
		return Potion{}, false
	}
	return *p, true
}

// EditPotion changes the registered potion with id, false if there is none. fn gets a copy to
// change.
func (s *Setup) EditPotion(id int32, fn func(p *Potion)) bool {
	if s.h.frozen {
		return false
	}
	return editEntry(s.h.game.potions, s.by(), id, func(p *Potion) { fn(p); p.ID = id }, nil)
}

// Potion returns the potion with id, false if there is none.
func (s *Host) Potion(id int32) (Potion, bool) {
	p, ok := s.game.potions.Get()[id]
	if !ok {
		return Potion{}, false
	}
	return *p, true
}

// potionMeta is the aux value set_potion gives an item: the potion's ID for potions, the ID
// plus 1 for arrows (0 is a plain arrow), as BDS gives them. An unknown potion name or another
// item keeps meta.
func (s *Host) potionMeta(item, potion string, meta int16) int16 {
	for id, p := range s.game.potions.Get() {
		if p == nil || p.Name != potion {
			continue
		}
		switch item {
		case itemname.Arrow:
			return int16(id + 1) //nolint:gosec // potion IDs are small
		case itemname.Potion, nameSplashPotion, nameLingeringPotion:
			return int16(id) //nolint:gosec // potion IDs are small
		}
		return meta
	}
	return meta
}

// vanillaPotions are BDS's potions, in ID order. effects are the registered effects, whose names
// the potions give.
func vanillaPotions(effects map[int32]*Effect) ([]Potion, error) {
	table, err := data.ReadPotions()
	if err != nil {
		return nil, err
	}
	ids := make(map[string]int32, len(effects))
	for id, e := range effects {
		ids[e.Name] = id
	}
	potions := make([]Potion, 0, len(table))
	for id, row := range table {
		p := Potion{ID: int32(id), Name: row.Name} //nolint:gosec // about fifty potions
		for _, e := range row.Effects {
			effect, ok := ids[e.Effect]
			if !ok {
				return nil, fmt.Errorf("player: potion %s: no effect %q", row.Name, e.Effect)
			}
			p.Effects = append(p.Effects, ActiveEffect{ID: effect, Duration: e.Ticks, Amplifier: e.Amplifier})
		}
		potions = append(potions, p)
	}
	return potions, nil
}

// waterColour is the colour of a potion with no effects that show, BDS's 0x385DC6.
const waterColour uint32 = 0xFF385DC6

// potionColour is BDS's mix of a potion's colour, as ARGB: each effect that shows
// counts its colour once per level, and the mix is their average. A potion with no effects
// is the colour of water; one whose effects all hide is black.
func (s *Host) potionColour(effects []ActiveEffect) uint32 {
	if len(effects) == 0 {
		return waterColour
	}
	var r, g, b, n float64
	for _, e := range effects {
		def, ok := s.game.effects.Get()[e.ID]
		if !ok || e.Hidden || def.NoParticles || e.Amplifier < 0 {
			continue
		}
		c := float64(e.Amplifier + 1)
		r += c * float64(def.Color>>16&0xFF)
		g += c * float64(def.Color>>8&0xFF)
		b += c * float64(def.Color&0xFF)
		n += c
	}
	if n == 0 {
		return 0
	}
	channel := func(v float64) uint32 { return uint32(min(max(v/n/0xFF, 0), 1) * 0xFF) }
	return 0xFF000000 | channel(r)<<16 | channel(g)<<8 | channel(b)
}

// startPotion starts drinking a potion, which any player may.
func (p *Player) startPotion(held ItemStack) {
	u := &p.using
	slot := p.inventory.held
	if u.active && u.slot == slot && u.item.Name == held.Name && u.item.Meta == held.Meta {
		return
	}
	*u = usingState{active: true, slot: slot, item: held, left: potionUseTicks, potion: true}
	p.sendActorFlags()
}

// drinkPotion is BDS's finished drink: every effect of the potion, at its full
// duration, then one potion used, the bottle.empty sound at the mouth and a glass bottle,
// which takes the potion's place when it was the last one and goes into the inventory (or
// drops) otherwise.
func (p *Player) drinkPotion(held ItemStack) {
	if pot, ok := p.s.Potion(int32(held.Meta)); ok {
		for _, e := range pot.Effects {
			if e.ID != 0 {
				p.GiveEffect(ActiveEffect{ID: e.ID, Amplifier: e.Amplifier, Duration: e.Duration})
			}
		}
	}
	if !p.creative() {
		p.useHeld()
	}
	if r := p.entity.Region(); r != nil {
		playSound(r, p.eyeBlock(), soundEvent{name: soundBottleEmpty, pos: p.AttachPos(AttachMouth), extra: -1, entity: entityname.Player}, nil)
	}
	bottle := ItemStack{Name: itemname.GlassBottle, Count: 1, NetID: p.s.stackIDs.Add(1)}
	inv := &p.inventory
	if inv.main[inv.held].Empty() {
		inv.main[inv.held] = bottle
		p.sendHeld()
	} else {
		p.giveOrDrop(bottle)
	}
	p.flush()
}

// soundBottleEmpty is BDS's sound 478, played when a potion is finished.
const soundBottleEmpty = "bottle.empty"

// aimRotation is BDS's throw aim: the pitch turned by the definition's angle
// offset, less of it the further up or down the thrower looks.
func aimRotation(rot world.Rotation, offset float32) world.Rotation {
	if offset != 0 {
		rot.Pitch += offset * float32(math.Cos(radians(float64(rot.Pitch))))
	}
	return rot
}

// splashReachFrom is the age in ticks from which splashReach grows.
const splashReachFrom = 2

// splashReach is BDS's growth of the boxes a splash reaches with the potion's age, from one
// tick earlier than its hit boxes grow (reach).
func (t *Projectile) splashReach() float32 {
	return min(max((float32(t.age)-splashReachFrom)*projectileReachStep, 0), projectileReachMax)
}

// splashShow is the splash's colour and item crack particles at the hit, BDS's LevelEvent
// 2002 with the potion's colour and five of 2009 with the item.
func (t *Projectile) splashShow(r *world.Region, at mgl32.Vec3, colour uint32, cracks bool) {
	block := world.BlockAt(at)
	levelEvent(r, block, at, packet.LevelEventParticlesPotionSplash, int32(colour)) //nolint:gosec // ARGB, as BDS sends it
	if !cracks {
		return
	}
	if it, ok := t.s.reg.Items.ByName(t.spec.ID); ok {
		for range splashItemParticles {
			levelEvent(r, block, at, packet.LevelEventParticleGenericSpawn, int32(it.ID)<<16|particleIconCrack)
		}
	}
}

// splash is BDS's thrown_potion_effect: the potion's effects on every player within its
// splash range of where it hit, measured to the player's box, at full strength on the one it
// hit and less the further off. Harmful effects from a player's potion pass other players by
// while pvp is off. Mobs take them too.
func (t *Projectile) splash(r *world.Region, e *world.Entity, hit projectileHit) {
	pot, _ := t.s.Potion(int32(t.potion))
	t.splashShow(r, hit.pos, t.s.potionColour(pot.Effects), true)
	if len(pot.Effects) == 0 {
		return
	}
	reach, rng := t.splashReach(), t.spec.SplashRange
	pos := e.Position()
	half := t.spec.Width / 2
	lo := mgl32.Vec3{pos[0] - half - rng - reach, pos[1] - rng/2 - reach, pos[2] - half - rng - reach}
	hi := mgl32.Vec3{pos[0] + half + rng + reach, pos[1] + t.spec.Height + rng/2 + reach, pos[2] + half + rng + reach}
	grow := mgl32.Vec3{reach, reach, reach}
	t.found = r.AppendEntitiesIn(t.found[:0], lo[0], lo[2], hi[0], hi[2])
	for _, o := range t.found {
		target, ok := effectTakerOf(o)
		if !ok {
			continue
		}
		boxLo, boxHi, has := target.BlastBox()
		if !has || !shape.Overlaps(lo, hi, boxLo, boxHi) {
			continue
		}
		near := shape.Clamp(hit.pos, boxLo.Sub(grow), boxHi.Add(grow))
		dist := near.Sub(hit.pos).LenSqr()
		if dist >= rng*rng {
			continue
		}
		scale := float32(1)
		if o != hit.entity {
			scale = 1 - float32(math.Sqrt(float64(dist)))/rng
		}
		t.splashOn(target, pot.Effects, scale)
	}
}

// splashOn gives target the splash's effects at scale: instant ones scaled, the others for
// a scaled share of their time, dropped when too short. Harmful effects from a player's
// potion pass players by while pvp is off.
func (t *Projectile) splashOn(target effectTaker, effects []ActiveEffect, scale float32) {
	g := t.s.game
	for _, eff := range effects {
		def, known := g.effects.Get()[eff.ID]
		if !known {
			continue
		}
		if _, player := target.(*Player); player && def.Harmful && t.owner != nil && !t.s.rules().PVP {
			continue
		}
		if def.Instant {
			target.takeInstant(eff.ID, eff.Amplifier, scale, t.source())
			continue
		}
		ticks := eff.Duration
		if ticks != EffectInfinite {
			ticks = max(int32(splashDurationScale*float32(ticks)), 0)
			ticks = int32(scale*float32(ticks) + 0.5)
			if ticks <= splashMinTicks {
				continue
			}
		}
		target.takeEffect(ActiveEffect{ID: eff.ID, Amplifier: eff.Amplifier, Duration: ticks})
		if o, ok := target.(*Mob); ok && t.owner != nil && eff.ID == EffectPoison && t.spec.ID == nameSplashPotion && o.m.Type() == entityname.Witch {
			t.owner.awardAchievement(protocol.AchievementTasteOfYourOwnMedicine)
		}
	}
}

// douseFire is BDS's douse_fire for a water potion hitting a block: the block beside the face
// it hit (the block itself when that is a campfire) and the four around it at its height lose
// their fire, and campfires there go out.
func (t *Projectile) douseFire(r *world.Region, hit projectileHit) {
	if t.potion != potionWater {
		return
	}
	base := hit.block
	if b, ok := r.Block(base, 0); !ok || !isCampfireName(t.s.reg.Blocks.Name(b)) {
		base = base.Add(cube.Pos{int(hit.normal[0]), int(hit.normal[1]), int(hit.normal[2])})
	}
	for _, at := range [...]cube.Pos{base, base.Add(cube.Pos{0, 0, 1}), base.Add(cube.Pos{-1, 0, 0}), base.Add(cube.Pos{0, 0, -1}), base.Add(cube.Pos{1, 0, 0})} {
		b, ok := r.Block(at, 0)
		if !ok {
			continue
		}
		switch {
		case attach.IsFire(t.s.reg.Blocks, b):
			if r.SetBlock(at, 0, t.s.reg.Blocks.Air()) {
				r.UpdateNeighbours(at)
			}
		case isCampfireName(t.s.reg.Blocks.Name(b)):
			if t.s.fire != nil {
				t.s.fire.DouseCampfire(r, at, false)
			}
		}
	}
}

// potionHit is what a potion's on hit subcomponents do where it lands.
func (t *Projectile) potionHit(r *world.Region, e *world.Entity, hit projectileHit, kind projectileHitKind) {
	if t.spec.DouseFire && kind == projectileHitBlock {
		t.douseFire(r, hit)
	}
	if t.spec.SplashPotion {
		t.splash(r, e, hit)
	}
	if t.spec.Cloud != nil {
		t.spawnCloud(r, hit.pos)
	}
}

// The ominous bottle as BDS 1.26.60 runs it (OminousBottleItem: constructor, use,
// useTimeDepleted). A patrol or raid captain drops one when a player
// kills it (loot_tables/entities/pillager_captain.json); its aux value is the amplifier.
const (
	// ominousUseTicks is the bottle's use duration, as BDS.
	ominousUseTicks = 32
	// ominousDuration is how long the Bad Omen lasts: 100 minutes.
	ominousDuration = 120000
	// ominousMaxAmplifier is the highest amplifier the bottle gives (level V).
	ominousMaxAmplifier = 4
)

// startOminousBottle starts drinking an ominous bottle, which any player may.
func (p *Player) startOminousBottle(held ItemStack) {
	u := &p.using
	slot := p.inventory.held
	if u.active && u.slot == slot && u.item.Name == held.Name && u.item.Meta == held.Meta {
		return
	}
	*u = usingState{active: true, slot: slot, item: held, left: ominousUseTicks, ominous: true}
	p.sendActorFlags()
}

// drinkOminousBottle is BDS's finished drink: Bad Omen for 100 minutes at the bottle's
// amplifier (its aux, kept to 0..4). A stronger Bad Omen the player has is taken away first,
// so the bottle's level is the one left. Then one bottle is used (not in creative) and the
// ominous_bottle.end_use sound plays at the mouth. Nothing is left behind.
func (p *Player) drinkOminousBottle(held ItemStack) {
	amp := min(max(int32(held.Meta), 0), ominousMaxAmplifier)
	if have, ok := p.Effect(EffectBadOmen); ok && have > amp {
		p.RemoveEffect(EffectBadOmen)
	}
	p.GiveEffect(ActiveEffect{ID: EffectBadOmen, Amplifier: amp, Duration: ominousDuration})
	if !p.creative() {
		p.useHeld()
	}
	if r := p.entity.Region(); r != nil {
		playSound(r, p.eyeBlock(), soundEvent{name: packet.SoundEventOminousBottleEndUse, pos: p.AttachPos(AttachMouth), extra: -1, entity: entityname.Player}, nil)
	}
	p.flush()
}
