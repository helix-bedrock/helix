package player

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/server/plugin"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix-data/statename"
)

// Breathing and drowning. A player runs the entity library's minecraft:breathable component,
// the same one mobs run, as BDS's players and mobs share BreathableComponent (1.26.60 tick):
// its numbers come from the player definition (15 seconds of air, hurt from
// -1 second, 3.75 seconds to breathe back in, no bubbles).

// The damage causes of running out of air.
const (
	DamageSuffocation DamageCause = mob.CauseSuffocation
	DamageDrowning    DamageCause = mob.CauseDrowning
)

// airTag is where BDS saves an actor's air supply.
const airTag = "Air"

// breathState is the player's air: the component and what clients were last told.
type breathState struct {
	b *state.Breathable
	// air and maxAir are the air data sent; flag is the breathing flag shown.
	air, maxAir int16
	// rules are the rules b was made with, which a plugin turned on or off may change.
	rules *state.BreathableConfig
	flag  bool
	// loaded is the saved air, applied when the component is made.
	loaded    int16
	hasLoaded bool
	// inWall is how long the player's breathing point has been in a block.
	inWall mob.WallTime
}

// Breathable is the player's minecraft:breathable component: its air supply (Air, SetAir)
// and its settings (Config, SetConfig, kept until the player leaves). Runs: the player's
// region.
func (p *Player) Breathable() *state.Breathable {
	rules := p.s.game.breathable.Table()
	if p.breath.b != nil && p.breath.rules != rules {
		// A player given settings of its own keeps them.
		if p.breath.rules == nil || reflect.DeepEqual(p.breath.b.Config(), *p.breath.rules) {
			p.breath.b.SetConfig(p.s.game.breathable.Get())
		}
		p.breath.rules = rules
	}
	if p.breath.b == nil {
		p.breath.rules = rules
		p.breath.b = state.NewBreathable(p.s.game.breathable.Get(), nil)
		p.breath.air, p.breath.maxAir, p.breath.flag = p.breath.b.Air(), p.breath.b.MaxAir(), true
		if p.breath.hasLoaded {
			p.breath.b.SetAir(p.breath.loaded)
		}
	}
	return p.breath.b
}

// SetBreathable replaces the player definition's minecraft:breathable for every player.
func (s *Setup) SetBreathable(c state.BreathableConfig) error {
	if s.h.frozen {
		return registry.ErrFrozen
	}
	s.h.game.breathable.Change(s.by(), func(cur *state.BreathableConfig) []plugin.Edit[state.BreathableConfig] {
		return plugin.Diff("breathable", cur, &c)
	})
	return nil
}

// vanillaBreathable reads the player definition's minecraft:breathable over BDS's defaults.
func vanillaBreathable() (state.BreathableConfig, error) {
	c := state.DefaultBreathable()
	raw, err := playerDefinition()
	if err != nil {
		return c, err
	}
	var def struct {
		Entity struct {
			Components struct {
				Breathable *struct {
					TotalSupply      *int32   `json:"total_supply"`
					SuffocateTime    *int32   `json:"suffocate_time"`
					InhaleTime       *float32 `json:"inhale_time"`
					BreathesAir      *bool    `json:"breathes_air"`
					BreathesWater    *bool    `json:"breathes_water"`
					BreathesLava     *bool    `json:"breathes_lava"`
					BreathesSolids   *bool    `json:"breathes_solids"`
					GeneratesBubbles *bool    `json:"generates_bubbles"`
				} `json:"minecraft:breathable"`
			} `json:"components"`
		} `json:"minecraft:entity"`
	}
	if err := json.Unmarshal(raw, &def); err != nil {
		return c, fmt.Errorf("player: breathable: %w", err)
	}
	b := def.Entity.Components.Breathable
	if b == nil {
		return c, nil
	}
	setIf(&c.TotalSupply, b.TotalSupply)
	setIf(&c.SuffocateTime, b.SuffocateTime)
	setIf(&c.InhaleTime, b.InhaleTime)
	setIf(&c.BreathesAir, b.BreathesAir)
	setIf(&c.BreathesWater, b.BreathesWater)
	setIf(&c.BreathesLava, b.BreathesLava)
	setIf(&c.BreathesSolids, b.BreathesSolids)
	setIf(&c.GeneratesBubbles, b.GeneratesBubbles)
	return c, nil
}

// setIf sets *dst to *v when the definition has v.
func setIf[T any](dst *T, v *T) {
	if v != nil {
		*dst = *v
	}
}

// tickBreath is the player's breathable tick. Creative and spectator players always breathe.
// Runs: the player's region, once a tick.
func (p *Player) tickBreath() {
	if p.entity == nil || p.dead() {
		return
	}
	r := p.entity.Region()
	if r == nil {
		return
	}
	p.tickWall(r)
	b := breather{p: p, r: r}
	if p.keepsAir() && b.UnderWater() {
		// The air neither runs down nor fills up.
		return
	}
	p.breathB, p.breathW = b, breathWorld{p: p, r: r}
	p.Breathable().TickFor(&p.breathB, &p.breathW, p.invulnerable())
	p.breathB, p.breathW = breather{}, breathWorld{}
}

// tickWall hurts a player whose breathing point is in a block. Runs: r's tick, once a tick.
func (p *Player) tickWall(r *world.Region) {
	block, ok := r.Block(world.BlockAt(p.AttachPos(AttachBreathing)), 0)
	if p.breath.inWall.Tick(ok && p.s.reg.Blocks.Properties(block).Suffocates) {
		p.TakeDamage(mob.WallDamage, DamageSource{Cause: DamageSuffocation})
	}
}

// breathesThrough reports suffocation of a player who can breathe where it is, which does nothing.
func (p *Player) breathesThrough(c DamageCause) bool {
	r := p.entity.Region()
	return c == DamageSuffocation && r != nil && p.Breathable().CanBreathe(breather{p: p, r: r})
}

// keepsAir reports a player whose air does not run down under water: one riding a mob with
// minecraft:underwater_mount_breathing, or with Breath of the Nautilus.
func (p *Player) keepsAir() bool {
	if _, ok := p.Effect(EffectBreathOfTheNautilus); ok {
		return true
	}
	o, ok := p.vehicle.(*Mob)
	return ok && !o.gone && o.m.UnderwaterMountBreathing()
}

// loadAir takes the saved air supply.
func (p *Player) loadAir(saved map[string]any) {
	if v, ok := saved[airTag].(int16); ok {
		p.breath.loaded, p.breath.hasLoaded = v, true
	}
}

// saveAir writes the air supply where BDS keeps it.
func (p *Player) saveAir(saved map[string]any) {
	if p.breath.b != nil {
		saved[airTag] = p.breath.b.Air()
	} else if p.breath.hasLoaded {
		saved[airTag] = p.breath.loaded
	}
}

// breathing reports the breathing actor flag the player shows.
func (p *Player) breathing() bool { return p.breath.b == nil || p.breath.flag }

// breather is the player as the breathable component sees it.
type breather struct {
	p *Player
	r *world.Region
}

func (b breather) Alive() bool { return !b.p.dead() }

// Breath is BDS's medium at the player's breathing point: the definition's
// block lists, then a bubble column as air, then water or lava in either layer, then a block BDS's breathing check calls
// solid (registry Suffocates: not glass, ice, leaves or slabs) whose collision bounds, one box
// around all of its boxes as BDS takes them, hold the point. A crawling or swimming player's
// breathing point stays at standing eye height, as BDS's does.
func (b breather) Breath(breathe, nonBreathe []string) state.Medium {
	s := b.p.s
	at := b.p.AttachPos(AttachBreathing)
	pos := world.BlockAt(at)
	block, ok := b.r.Block(pos, 0)
	if !ok {
		return state.MediumAir
	}
	name := s.reg.Blocks.Name(block)
	switch {
	case descriptorsHave(breathe, name):
		return state.MediumBreathable
	case descriptorsHave(nonBreathe, name):
		return state.MediumNotBreathable
	}
	if _, column := s.shapes().BubbleColumn(block); column {
		// BDS counts a bubble column as air before it looks at the water it holds:
		// a column refills air.
		return state.MediumAir
	}
	if liq, ok := s.liquidIn(b.r, pos); ok {
		switch s.reg.Blocks.Properties(liq).Material {
		case registry.MaterialWater:
			return state.MediumWater
		case registry.MaterialLava:
			return state.MediumLava
		}
	}
	if !s.reg.Blocks.Properties(block).Suffocates {
		return state.MediumAir
	}
	in := at.Sub(mgl32.Vec3{float32(pos[0]), float32(pos[1]), float32(pos[2])})
	if lo, hi, ok := boxBounds(s.shapes().At(b.r, pos, block)); ok &&
		in[0] >= lo[0] && in[0] <= hi[0] && in[1] >= lo[1] && in[1] <= hi[1] && in[2] >= lo[2] && in[2] <= hi[2] {
		return state.MediumSolid
	}
	return state.MediumAir
}

// boxBounds is the one box around every box, as BDS's block shape for the breathing check;
// false when there are none.
func boxBounds[B ~[6]float32](boxes []B) (lo, hi mgl32.Vec3, ok bool) {
	for i, box := range boxes {
		if i == 0 {
			lo, hi = mgl32.Vec3{box[0], box[1], box[2]}, mgl32.Vec3{box[3], box[4], box[5]}
			continue
		}
		for k := 0; k < 3; k++ {
			lo[k], hi[k] = min(lo[k], box[k]), max(hi[k], box[k+3])
		}
	}
	return lo, hi, len(boxes) > 0
}

// descriptorsHave reports name among block descriptors, which may leave out minecraft:.
func descriptorsHave(list []string, name string) bool {
	for _, d := range list {
		if identifier.Full(d) == name {
			return true
		}
	}
	return false
}

func (b breather) HasEffect(id int) bool {
	_, ok := b.p.Effect(int32(id)) //nolint:gosec // effect IDs are small
	return ok
}

// UnderWater matches BDS with water: water at the breathing point
// whose surface is above it.
func (b breather) UnderWater() bool {
	return b.p.underWater()
}

// underSurface reports whether at is in water and below its surface: flowing water is
// lower than its block.
func (s *Host) underSurface(r *world.Region, at mgl32.Vec3) bool {
	pos := world.BlockAt(at)
	liq, ok := s.liquidIn(r, pos)
	if !ok || s.reg.Blocks.Properties(liq).Material != registry.MaterialWater {
		return false
	}
	return s.liquidHeightOf(liq, pos) > at[1]
}

// SetFlag shows the breathing flag; the component sets no other.
func (b breather) SetFlag(n int, on bool) {
	if n != protocol.EntityDataFlagBreathing || b.p.breath.flag == on {
		return
	}
	b.p.breath.flag = on
	b.p.sendActorFlags()
	b.p.send(actorDataAt(b.p.runtimeID, protocol.EntityMetadata{protocol.EntityDataKeyFlags: b.p.actorFlags()}, b.p.entity.Tick()))
}

func (b breather) AttachPos(loc int) behavior.Vec3 {
	v := b.p.AttachPos(AttachPoint(loc)) //nolint:gosec // BDS's actor locations
	return behavior.Vec3{X: v[0], Y: v[1], Z: v[2]}
}

// Respiration is the highest Respiration level the player wears.
func (b breather) Respiration() int32 {
	best := int32(0)
	for _, it := range b.p.Armour().Items() {
		for _, e := range it.Enchants() {
			if e.ID == item.EnchantRespiration {
				best = max(best, int32(e.Level))
			}
		}
	}
	return best
}

func (b breather) Hurt(cause int, amount float32) {
	b.p.s.game.sys.Hurt(b.p, amount, DamageSource{Cause: DamageCause(cause)}) //nolint:gosec // a cause number
}

// SetAirSupply sends the air data to the player and those who see it when it changes.
func (b breather) SetAirSupply(air, maxAir int16) {
	p := b.p
	if p.breath.air == air && p.breath.maxAir == maxAir {
		return
	}
	p.breath.air, p.breath.maxAir = air, maxAir
	pk := actorDataAt(p.runtimeID, protocol.EntityMetadata{protocol.EntityDataKeyAirSupply: air, protocol.EntityDataKeyAirSupplyMax: maxAir}, p.entity.Tick())
	p.entity.Send(pk)
	p.send(pk)
}

// LevelEventData sends the breathable component's bubbles to those near the player.
func (b breather) LevelEventData(id int32, at behavior.Vec3, data int32) {
	levelEvent(b.r, b.p.eyeBlock(), mgl32.Vec3{at.X, at.Y, at.Z}, id, data)
}

// breathWorld is the world as the breathable component sees it from a player.
type breathWorld struct {
	p *Player
	r *world.Region
}

// Random is the random the breathable tick rolls with.
func (w breathWorld) Random() behavior.Random { return breathRandom{} }

// breathRandom is the random the breathable tick rolls Respiration with.
type breathRandom struct{}

// NextInt returns 0 to n-1, 0 for n of 0 or less.
func (breathRandom) NextInt(n int32) int32 {
	if n <= 0 {
		return 0
	}
	return rand.Int32N(n) //nolint:gosec // gameplay randomness
}

// NextFloat returns 0 up to 1.
func (breathRandom) NextFloat() float32 { return rand.Float32() } //nolint:gosec // gameplay randomness

// NextBool returns true or false.
func (breathRandom) NextBool() bool { return rand.IntN(2) == 0 } //nolint:gosec // gameplay randomness

// NextGaussian returns a normally spread number.
func (breathRandom) NextGaussian() float32 { return float32(rand.NormFloat64()) } //nolint:gosec // gameplay randomness

// liquidIn returns the liquid at pos: the block itself, else its second layer.
func (s *Host) liquidIn(r *world.Region, pos cube.Pos) (uint32, bool) {
	for layer := uint8(0); layer < 2; layer++ {
		b, ok := r.Block(pos, layer)
		if !ok {
			return 0, false
		}
		switch s.reg.Blocks.Properties(b).Material {
		case registry.MaterialWater, registry.MaterialLava:
			return b, true
		}
	}
	return 0, false
}

// liquidHeightOf matches BDS of liquid block liq at pos.
func (s *Host) liquidHeightOf(liq uint32, pos cube.Pos) float32 {
	depth, _ := s.reg.Blocks.States(liq)[statename.LiquidDepth].(int32)
	if depth >= liquid.FallingDepth {
		depth = 0
	}
	return float32(pos[1]) + 1 - float32(depth)/liquidLevels
}
