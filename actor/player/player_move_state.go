package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// MoveFlag is one of the movement states a player is in, as BDS keeps it
// in the player's actor flags and other players see it.
type MoveFlag uint8

// The movement flags.
const (
	MoveSneaking MoveFlag = iota
	MoveSprinting
	MoveSwimming
	MoveGliding
	MoveCrawling
	moveFlagCount
)

// moveFlagInputs are each flag's start and stop input flags in
// PlayerAuthInput, and the actor flag BDS sets for it.
var moveFlagInputs = [moveFlagCount]struct {
	start, stop int
	actor       uint32
}{
	MoveSneaking:  {packet.InputFlagStartSneaking, packet.InputFlagStopSneaking, protocol.EntityDataFlagSneaking},
	MoveSprinting: {packet.InputFlagStartSprinting, packet.InputFlagStopSprinting, protocol.EntityDataFlagSprinting},
	MoveSwimming:  {packet.InputFlagStartSwimming, packet.InputFlagStopSwimming, protocol.EntityDataFlagSwimming},
	MoveGliding:   {packet.InputFlagStartGliding, packet.InputFlagStopGliding, protocol.EntityDataFlagGliding},
	MoveCrawling:  {packet.InputFlagStartCrawling, packet.InputFlagStopCrawling, protocol.EntityDataFlagCrawling},
}

// MoveInfo is one movement of a player, as the movement systems after it
// see it. Positions are eye positions, as the client sends them.
type MoveInfo struct {
	From, To mgl32.Vec3
	// OnGround is set when the player collided vertically while not
	// moving up.
	OnGround bool
	// InWater is set when the player's box touches water (see
	// Host.boxLiquid); HeadInWater when its eyes are in water, below the
	// surface.
	InWater, HeadInWater bool
	// Climbing is set when the block at the player's feet is climbable.
	Climbing bool
}

// Moving reports whether the player is in movement state f. Runs: the
// player's region.
func (p *Player) Moving(f MoveFlag) bool { return f < moveFlagCount && p.move.flags&(1<<f) != 0 }

// SetMoving puts the player in or out of movement state f and shows the
// change to the players who see it. Runs: the player's region.
func (p *Player) SetMoving(f MoveFlag, on bool) {
	if f >= moveFlagCount || p.Moving(f) == on {
		return
	}
	p.move.flags ^= 1 << f
	p.sendActorFlags()
}

// FallDistance returns how far the player has fallen since it last stood
// or swam. Runs: the player's region.
func (p *Player) FallDistance() float32 { return p.move.fall }

// SetFallDistance sets the player's fall distance. Runs: the player's
// region.
func (p *Player) SetFallDistance(d float32) { p.move.fall = d }

// moveState is the player's movement state on its region.
type moveState struct {
	// forward is how far the client's stick or keys push forward.
	forward float32
	flags   uint8
	fall    float32
	// velocity is the player's last movement, as knockback starts from it.
	velocity mgl32.Vec3
	// moved is how far the last movement took the player, BDS's
	// PostTickPositionDeltaComponent. velocity is not that: a client stuck in a berry
	// bush or cobweb sends 0 there while it still moves.
	moved mgl32.Vec3
	// inBerry is whether the server last found the player inside a grown sweet berry bush;
	// soundTick is the tick a client sound was last played for it.
	inBerry   bool
	soundTick uint64
	// climbing, inWater and onGround are what the last movement found.
	climbing, inWater, onGround bool
	// inLava is whether the last movement found the player's box in lava.
	inLava bool
	// headInWater is whether the last movement found water at the player's eyes; the
	// underwater enter and exit sounds play when it changes.
	headInWater bool
	// airTicks is how many movements in a row the server found the player off the ground,
	// airFrom the height it left the ground at and airTop the highest it got since (canCrit).
	airTicks        int32
	airFrom, airTop float32
	// sneakDown is whether the client's last input held the sneak key, so letting it go
	// ends the sneaking the held key started (vanillaMoveFlags).
	sneakDown bool
	// wind is the flight a wind charge or a mace smash began.
	wind windFlight
}

// glideInput is the client asking to start or stop gliding. A start goes through the
// StartGlide system, and a refused one is sent back, as BDS's server decides gliding.
func (p *Player) glideInput(start, stop bool) {
	switch {
	case stop:
		p.SetGliding(false)
	case start && !p.Gliding():
		if p.s.game.sys.StartGlide(p) {
			p.SetGliding(true)
			return
		}
		p.sendOwnFlags()
	}
}

// actorFlags are the player's actor flags as other players see them.
func (p *Player) actorFlags() int64 {
	f := int64(ownFlags | 1<<protocol.EntityDataFlagShowName | 1<<protocol.EntityDataFlagAlwaysShowName)
	for i, in := range moveFlagInputs {
		if p.move.flags&(1<<i) != 0 {
			f |= 1 << in.actor
		}
	}
	if p.using.active {
		f |= 1 << protocol.EntityDataFlagUsingItem
	}
	if p.riding {
		f |= 1 << protocol.EntityDataFlagRiding
	}
	if p.burn.ticks > 0 {
		f |= 1 << protocol.EntityDataFlagOnFire
	}
	if p.breathing() {
		f |= 1 << protocol.EntityDataFlagBreathing
	}
	if p.spin.active {
		f |= 1 << protocol.EntityDataFlagDamageNearbyMobs
	}
	if p.freeze.shaking {
		f |= 1 << protocol.EntityDataFlagShaking
	}
	if _, ok := p.Effect(EffectInvisibility); ok {
		f |= 1 << protocol.EntityDataFlagInvisible
	}
	return f
}

// actorFlagsTwo are the player's second set of actor flags as other players see them.
func (p *Player) actorFlagsTwo() int64 { return ownFlagsTwo | p.shieldFlags() }

// sendActorFlags shows the player's actor flags to the players who see it. The
// client set them itself when it asked.
func (p *Player) sendActorFlags() {
	if p.entity == nil {
		return
	}
	if r := p.entity.Region(); r != nil {
		r.Broadcast(p.eyeBlock(), actorDataAt(p.runtimeID, protocol.EntityMetadata{protocol.EntityDataKeyFlags: p.actorFlags(), protocol.EntityDataKeyFlagsTwo: p.actorFlagsTwo()}, p.entity.Tick()), p.viewer)
	}
}

// vanillaMoveFlags takes the player's movement states from its input's
// start and stop flags. BDS decides them in its own simulation of the
// player's movement; Helix takes the client's movement as it is (the
// simulation belongs to the anti-cheat module), so it takes the states the
// client's simulation reached too.
func vanillaMoveFlags(p *Player, in protocol.InputFlags) {
	p.flyInput(in.Load(packet.InputFlagStartFlying), in.Load(packet.InputFlagStopFlying))
	for f, fl := range moveFlagInputs {
		if MoveFlag(f) == MoveGliding {
			p.glideInput(in.Load(fl.start), in.Load(fl.stop))
			continue
		}
		if MoveFlag(f) == MoveSneaking {
			sneakInput(p, in, fl.start, fl.stop)
			continue
		}
		switch {
		case in.Load(fl.stop):
			p.askMoving(MoveFlag(f), false)
		case in.Load(fl.start):
			p.askMoving(MoveFlag(f), true)
		}
	}
}

// sneakInput takes the player's sneaking from its input. Matches BDS: a held sneak key
// starts sneaking even when the client sends no start (shift and jump pressed together,
// or shift to fly down), and a stop does not end it while the key is still held. Letting
// the key go ends it, as a client that never sneaked itself (flying down) sends no stop,
// unless the client says it still sneaks (a toggled sneak). Placing against a block, or
// opening it, depends on this.
func sneakInput(p *Player, in protocol.InputFlags, start, stop int) {
	down, was := in.Load(packet.InputFlagSneakDown), p.move.sneakDown
	p.move.sneakDown = down
	switch {
	case down:
		p.askMoving(MoveSneaking, true)
	case in.Load(stop):
		p.askMoving(MoveSneaking, false)
	case in.Load(start):
		p.askMoving(MoveSneaking, true)
	case was && !in.Load(packet.InputFlagSneaking) && !in.Load(packet.InputFlagPersistSneak):
		p.askMoving(MoveSneaking, false)
	}
}

// vanillaJump is BDS's JumpExhaustion: a jump costs the sprint jump
// exhaustion while sprinting, else the jump exhaustion; nothing in
// creative.
func vanillaJump(p *Player) {
	if p.creative() {
		return
	}
	cost := p.Tuning(TuneExhaustJump)
	if p.Moving(MoveSprinting) {
		cost = p.Tuning(TuneExhaustSprintJump)
	}
	p.s.game.sys.Exhaust(p, cost)
}

// afterMove runs the systems that follow a movement: fall distance and the
// exhaustion of moving, in BDS's order.
func (p *Player) afterMove(from mgl32.Vec3, collided bool) {
	if p.entity == nil {
		return
	}
	r := p.entity.Region()
	if r == nil {
		return
	}
	to := p.entity.Position()
	m := MoveInfo{From: from, To: to, OnGround: collided && to[1] <= from[1] && p.groundUnder(r, to)}
	feet := world.BlockAt(to.Sub(mgl32.Vec3{0, posHeight, 0}))
	m.HeadInWater = p.s.underSurface(r, to)
	lo, hi := p.box(to)
	water, lava := p.s.boxLiquid(r, lo, hi)
	m.InWater = water
	if b, ok := r.Block(feet, 0); ok {
		m.Climbing = p.s.climbableBlock(b)
	}
	p.waterSounds(r, mob.Wet{Water: p.move.inWater, Lava: p.move.inLava, Head: p.move.headInWater}, mob.Wet{Water: water, Lava: lava, Head: m.HeadInWater})
	p.move.climbing, p.move.inWater, p.move.onGround = m.Climbing, m.InWater, m.OnGround
	p.move.headInWater, p.move.inLava = m.HeadInWater, lava
	p.trackAir(to[1], m.OnGround || m.InWater || m.Climbing)
	p.trackVibrations(r, &m)
	p.tickWindFlight(r, &m)
	sys := p.s.game.sys
	sys.Fall(p, &m)
	// BDS's FoodExhaustionSystem leaves out anyone riding.
	if p.vehicle != nil {
		return
	}
	if cost := sys.MoveCost(p, &m); cost > 0 {
		sys.Exhaust(p, cost)
	}
}

// How far a box is shrunk on each side before BDS looks for lava and for water in it: an
// entity whose feet are less than 0.4 deep is not in the water.
var (
	lavaShrink  = mgl32.Vec3{0.1, 0.4, 0.1}
	waterShrink = mgl32.Vec3{0.001, 0.401, 0.001}
)

// box is the player's box in its current pose with its eyes at at.
func (p *Player) box(at mgl32.Vec3) (lo, hi mgl32.Vec3) {
	lo = mgl32.Vec3{at[0] - playerHalfWidth, at[1] - posHeight, at[2] - playerHalfWidth}
	return lo, mgl32.Vec3{at[0] + playerHalfWidth, lo[1] + p.poseHeight(), at[2] + playerHalfWidth}
}

// boxLiquid reports whether the box lo to hi is in water or in lava, matching BDS: it is in
// lava when a block of the box shrunk by lavaShrink holds some, whatever its height, and
// only without that in water, by the box shrunk by waterShrink.
func (s *Host) boxLiquid(r *world.Region, lo, hi mgl32.Vec3) (water, lava bool) {
	if s.boxHolds(r, lo, hi, lavaShrink, registry.MaterialLava) {
		return false, true
	}
	return s.boxHolds(r, lo, hi, waterShrink, registry.MaterialWater), false
}

// boxHolds reports whether a block touched by the box lo to hi, shrunk by by on each side,
// holds the liquid m in either layer. A side too short to shrink becomes its middle.
func (s *Host) boxHolds(r *world.Region, lo, hi, by mgl32.Vec3, m uint8) bool {
	for i := range lo {
		a, z := lo[i]+by[i], hi[i]-by[i]
		if a > z {
			a = (lo[i] + hi[i]) * 0.5
			z = a
		}
		lo[i], hi[i] = a, z
	}
	from, to := world.BlockAt(lo), world.BlockAt(hi)
	for x := from[0]; x <= to[0]; x++ {
		for y := from[1]; y <= to[1]; y++ {
			for z := from[2]; z <= to[2]; z++ {
				if liq, ok := s.liquidIn(r, cube.Pos{x, y, z}); ok && s.reg.Blocks.Properties(liq).Material == m {
					return true
				}
			}
		}
	}
	return false
}

// vanillaMoveCost is BDS's FoodExhaustionSystem: with the head in water
// the distance moved costs the swim exhaustion, in water the horizontal
// distance does, and on the ground the horizontal distance costs the
// sprint or walk exhaustion. Nothing in creative or in the air.
func vanillaMoveCost(p *Player, m *MoveInfo) float32 {
	if p.creative() {
		return 0
	}
	d := m.To.Sub(m.From)
	flat := float32(math.Sqrt(float64(d[0]*d[0] + d[2]*d[2])))
	switch {
	case m.HeadInWater:
		return d.Len() * p.Tuning(TuneExhaustSwim)
	case m.InWater:
		return flat * p.Tuning(TuneExhaustSwim)
	case m.OnGround && p.Moving(MoveSprinting):
		return flat * p.Tuning(TuneExhaustSprint)
	case m.OnGround:
		return flat * p.Tuning(TuneExhaustWalk)
	}
	return 0
}
