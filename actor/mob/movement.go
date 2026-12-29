package mob

import (
	"github.com/helix-bedrock/entity/attribute"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/componentname"
	"github.com/helix-bedrock/entity/move"
	"github.com/helix-bedrock/entity/nav"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/entity/physics"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/mob/dragon"
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/game/effect"
	"github.com/helix-bedrock/helix/game/gameevent"
)

// move is TickPhysics' work; it leaves tickAI set when the AI half should run.
func (m *Mob) move() (remove bool) {
	if m.inst.Changed() || m.inst.Components() == nil {
		m.refresh()
	}
	if m.ride.ridersQueued {
		m.ride.ridersQueued = false
		m.do(op{kind: opAddRiders})
	}
	if m.hurtTime > 0 {
		m.hurtTime--
	}
	m.forgetHurtBy()
	m.wasHurt, m.hurtThisTick = m.hurtThisTick, false
	if m.playerHitTime > 0 {
		m.playerHitTime--
	}
	if m.Dead() {
		// A death that skipped Hurt (health set to 0) runs the class's death here.
		m.horseDied()
		m.transformTick()
		m.deathTime++
		ends := max(DeathTicks, m.wither.deathTicks)
		if m.isDragon() {
			// The dragon stays where it is as it dies, for longer than other mobs, and roars
			// once on the tick BDS's death tick sees dragon.DeathSoundAt. The rise players
			// see after a fight is their client's own.
			if m.deathTime-1 == dragon.DeathSoundAt {
				m.PlaySoundAt(soundDeath, m.AttachPos(attachBody))
			}
			m.body.Vel = behavior.Vec3{}
			m.body.PrevPos = m.body.Pos
			ends = dragon.DeathTicks
		}
		if m.deathTime >= ends {
			m.queueSlimeSplit()
			return true
		}
		return false
	}
	if !m.entered {
		// It knows the liquid it appeared in before anything asks for it: the sun does not light it there.
		m.body.UpdateLiquid(physWorld{&m.v}, m.ridingBoat())
	}
	m.dropInvalidTarget()
	if own := m.class.tick; own != nil {
		own(m)
	}
	if m.stateTick() || m.lifeTick() {
		return true
	}
	m.madTick()
	m.standTick()
	m.dashTick()
	m.flowerTick()
	if own := m.class.lateTick; own != nil {
		own(m)
	}
	m.wallTick()
	m.freezeTick()
	m.dwellerTick()
	m.prevPitch, m.prevYaw = m.pitch, m.yaw
	m.lookSet = false
	m.idleTick()
	m.ticks++

	m.noAITick = m.flags.Has(FlagNoAI)
	m.squidPreStep()
	if own := m.class.preStep; own != nil {
		own(m)
	}
	m.stillTick = m.ridingStill()
	if !m.stillTick {
		m.dragonSounds()
		m.physicsTick()
		m.squidStep()
		m.dragonStep()
		m.movedTick()
	}
	if own := m.class.moved; own != nil {
		own(m)
	}
	m.trackMovement()
	m.breakBlocksTick()
	m.tickAI = true
	return false
}

// moveControl runs the movement component's control on the wanted position navigation set.
func (m *Mob) moveControl() {
	if !m.hasMove {
		return
	}
	b := move.Body{
		Pos: m.body.Pos, Vel: m.body.Vel, Box: m.body.Box, Width: m.body.Width,
		Pitch: m.pitch, Yaw: m.yaw, BodyYaw: m.bodyYaw, HeadYaw: m.headYaw, Flags: m.flags,
		OnGround: m.body.OnGround, WasOnGround: m.wasOnGround, WasInWater: m.body.WasInWater, InWater: m.body.LiquidPulls(physWorld{&m.v}),
		MovementSpeed: m.speedAttr.Value(), AirSpeed: m.body.AirSpeed, MaxAutoStep: m.body.MaxAutoStep,
		Speed: m.speedSetting, MoveSpeed: m.moveSpeed,
		LocalMove: m.body.Input, Jump: &m.jump, Look: &m.look,
	}
	b.Eye.X, b.Eye.Y, b.Eye.Z = m.headPos()
	// The walking controls speed up towards the end of the path the mob follows (as
	// BDS's move control does with the navigation's last node); without them the speed stays 0.
	var end path.Pos
	if m.nv != nil {
		if p, _ := m.nv.Path(); p != nil && len(p.Points) > 0 {
			end = p.Points[len(p.Points)-1].Pos
			b.PathEnd = &end
		}
	}
	var target path.Vec3
	if t := m.rt.Env.Actor(m.v.r, m.target); t != nil {
		target = t.Pos()
		b.Target = &target
	}
	switch m.movement.Name {
	case componentname.MovementGeneric:
		move.Generic(pathWorld{&m.v}, &b, &m.ctl)
	case componentname.MovementFly:
		move.Fly(&b, &m.ctl)
	case componentname.MovementHover:
		move.Hover(&b, &m.ctl)
	case componentname.MovementJump:
		m.slimeMove(&b)
	case componentname.MovementSway:
		m.swayMove(&b)
	case componentname.MovementAmphibious:
		move.Amphibious(&b, &m.ctl, m.nv != nil && !m.nv.Done(), m.underwaterSpeed, m.body.Height)
	case componentname.MovementSkip:
		m.hopMove(&b)
	case componentname.MovementGlide:
		if g := m.movement.Glider; g != nil {
			move.Glide(&b, &m.ctl, g, m.body.HorizontalCollision[0] || m.body.HorizontalCollision[1])
		}
	case componentname.MovementDolphin:
		m.dolphinMove(&b)
	default:
		move.Basic(&b, &m.ctl)
	}
	// A mob on a player's shoulder keeps its yaw, as BDS, which never sends a shoulder
	// parrot's yaw: the client turns it with the player.
	if !m.ride.onPlayer {
		m.yaw, m.bodyYaw = b.Yaw, b.BodyYaw
	}
	// The controls' moving drives the next move (ctlMoving); the moving flag clients see is
	// whether the mob really moved (movedTick, Seated).
	m.ctlMoving = b.Flags.Has(flagMoving)
	b.Flags.Set(flagMoving, m.flags.Has(flagMoving))
	m.pitch = b.Pitch
	m.speedSetting, m.moveSpeed = b.Speed, b.MoveSpeed
	m.body.Input = b.LocalMove
	m.body.Vel = b.Vel
	// The controls set flags such as moving, which BDS sends: a client stops a parrot's
	// dance when it moves.
	if m.flags != b.Flags {
		m.flags = b.Flags
		m.flagsChanged()
	}
}

// travelSpeed is the speed the ground and water travel move a mob by. BDS reads the mob's
// speed setting there, not its movement attribute, so a mob walking at a speed modifier
// moves by the attribute times the modifier, squared by the move input. A mob a player
// steers with WASD has its setting set to the movement attribute first, as BDS does for a
// vehicle with a controlling rider (its sprint bonus is not ported).
func (m *Mob) travelSpeed() float32 {
	if m.flags.Has(state.FlagWASDControlled) {
		m.speedSetting = m.speedAttr.Value()
	}
	return m.speedSetting
}

func (m *Mob) physicsTick() {
	m.body.PrevPos = m.body.Pos
	m.body.Yaw = m.yaw
	m.body.Flags = m.flags
	m.body.Flags.Set(flagMoving, m.ctlMoving)
	m.body.NoBlockCollision = !m.flags.Has(FlagCollision)
	m.body.MovementSpeed = m.travelSpeed()
	// A rider-steered flyer without gravity (a harnessed happy ghast) loses its up and down
	// speed as it loses its level speed, as BDS's float travel damps all three axes alike;
	// otherwise a climb or a drift down it was given never stopped.
	m.body.VerticalFriction = m.flags.Has(state.FlagWASDFreeCameraControlled) && !m.flags.Has(FlagHasGravity)
	m.body.DepthStrider = 0
	if h, ok := m.hooks.(DepthStriderHooks); ok && m.body.WasInWater {
		m.body.DepthStrider = h.DepthStrider(m)
	}
	m.effectsToBody()
	air, steered := m.steerMove()
	m.body.Attrs.Underwater, m.body.Attrs.Lava = &m.underwaterSpeed, &m.lavaSpeed
	m.body.Jumping = m.jump.Jumping
	m.jump.Jumping = false
	m.body.Nav = physics.Nav{Present: m.nv != nil, Following: m.nv != nil && !m.nv.Done()}
	if m.nv != nil {
		if m.nv.Kind == nav.KindFloat {
			m.body.Nav.Travel = physics.NavTravelFloat
		}
		m.body.Nav.CanSink = m.nv.Flags&nav.FlagCanSink != 0
		m.body.Nav.CanWalkInLava = m.nv.Flags&nav.FlagCanWalkInLava != 0
	}
	if t := m.rt.Env.Actor(m.v.r, m.target); t != nil {
		m.body.HasTarget, m.body.Target = true, t.Pos()
	} else {
		m.body.HasTarget = false
	}
	m.blockClimb()
	m.beforeMove()
	m.applyBody()
	if !m.entered {
		m.entered = true
		m.body.Enter(physWorld{&m.v}, m.ridingBoat())
	}
	m.liquidPush()
	if own := m.class.preTravel; own != nil {
		own(m)
	}
	m.wasOnGround = m.body.OnGround
	m.body.Tick(physWorld{&m.v})
	if steered {
		m.body.AirSpeed = air
	}
	m.showSlimeJump()
	if !m.customBox {
		m.body.Box = boxAt(m.body.Pos, m.body.Width, m.body.Height)
	}
	was := m.wet()
	m.body.UpdateLiquid(physWorld{&m.v}, m.ridingBoat())
	m.waterSplash(was.Water)
	m.body.HeadInWater = m.headInWater()
	m.lavaSplash(was)
	m.blockSlowdown()
	m.traceBlocks()
}

// movedTick sets the moving flag clients see: on while the mob's position changes, by its
// own steps, a fall or a push, as the captures of BDS show (a parrot's dance stops on it).
func (m *Mob) movedTick() {
	dx, dy, dz := m.body.Pos.X-m.body.PrevPos.X, m.body.Pos.Y-m.body.PrevPos.Y, m.body.Pos.Z-m.body.PrevPos.Z
	m.SetFlag(flagMoving, dx*dx+dy*dy+dz*dz > seatMovingSq)
}

// liquidPush is BDS 1.26.60's LiquidPhysicsSystem push before the mob moves: the
// current of the lava or water in the body's liquid boxes, the same push items get. Lava
// counts before water, so a mob with lava only in an extra collision box is in lava, whose
// current is not looked for there, and the water around it does not push it either.
func (m *Mob) liquidPush() {
	lava, water := m.body.LiquidBoxes()
	area := liquid.Covered(water)
	for _, box := range m.body.SubBoxes {
		if (physWorld{&m.v}).ContainsMaterial(box, path.MaterialLava) {
			area = liquid.Area{Min: cube.Pos{1, 1, 1}} // no blocks
			break
		}
	}
	push := liquid.Push(m.v.blocks.reg, m.v.r, liquid.Covered(lava), area)
	m.body.Vel.X += push[0]
	m.body.Vel.Y += push[1]
	m.body.Vel.Z += push[2]
	if push != [3]float32{} {
		m.traceVel("liquid current", behavior.Vec3{X: push[0], Y: push[1], Z: push[2]})
	}
}

// ridingBoat reports a vehicle that is a boat, whose riders BDS never counts as in water.
func (m *Mob) ridingBoat() bool {
	v := m.Vehicle()
	if v == behavior.NoID {
		return false
	}
	a := m.rt.Env.Actor(m.v.r, v)
	if a == nil {
		return false
	}
	return IsBoat(a.Type())
}

// headInWater matches BDS 1.26.60 with water: the block at
// the mob's eyes is water whose surface, by BDS's liquid height, is above them.
func (m *Mob) headInWater() bool {
	eyes := m.Eyes()
	p := path.Pos{X: floor32(m.body.Pos.X), Y: floor32(eyes.Y), Z: floor32(m.body.Pos.Z)}
	b := m.v.block(p, 0)
	if m.v.blocks.Path(b).Material != path.MaterialWater {
		return false
	}
	depth, _ := m.v.blocks.reg.States(b)[statename.LiquidDepth].(int32)
	if depth >= liquidFalling {
		depth = 0
	}
	return float32(p.Y)+1-float32(depth)/liquidLevels > eyes.Y
}

// Knock pushes the mob as a hit does.
func (m *Mob) Knock(v behavior.Vec3) {
	m.traceVel("knocked", v)
	m.body.Vel = v
}

// The liquid depths: liquidFalling and above is falling liquid, a full block; liquidLevels
// divides the depth into the block's height.
const (
	liquidFalling = 8
	liquidLevels  = 9
)

// Sneaking, sprinting and the movement attribute's modifiers (ocelotattack's Prowler).
// In BDS 1.26.60 sneaking sets actor flag 1; sprinting sets flag 3 and adds or removes the "Sprinting speed boost" modifier
// (UUID D208FC00-42AA-4AAD-9276-D5446530DE43, 0.3, multiply total, on the current value) on
// the movement attribute, which works its value out as BDS does (entity/attribute).

// flagSneaking matches BDS's actor flag.
const flagSneaking = protocol.EntityDataFlagSneaking

// sprintModifier matches BDS's speed boost: "Sprinting speed boost", 0.3 multiply total on
// the value, never saved.
func sprintModifier() attribute.Modifier {
	return attribute.Modifier{ID: sprintID, Name: "Sprinting speed boost", Amount: 0.3, Operation: attribute.OperationMultiplyTotal, Operand: attribute.OperandValue}
}

// SetSneaking implements behavior.Prowler.
func (m *Mob) SetSneaking(on bool) { m.SetFlag(flagSneaking, on) }

// Sneaking reports the sneaking actor flag.
func (m *Mob) Sneaking() bool { return m.flags.Has(flagSneaking) }

// SetSprinting implements behavior.Prowler.
func (m *Mob) SetSprinting(on bool) {
	m.SetFlag(behavior.FlagSprinting, on)
	if on {
		m.speedAttr.AddModifier(sprintModifier())
	} else {
		m.speedAttr.RemoveModifier(sprintID)
	}
}

// Movement game events (minecraft:game_event_movement_tracking), as BDS 1.21.3 posts them
// each tick for every living mob; the component only sets which:
//   - on the ground, in a liquid, climbing, in scaffolding, powder snow or cobweb it adds
//     its move to a distance: 3 times the horizontal distance, plus 3 times the vertical one
//     when in a liquid or climbing. Each time the distance reaches the next step (one more
//     than it then is), it posts swim in a liquid or entity_move otherwise.
//   - anywhere else (in the air) it posts flap every 10 ticks.
const (
	gameEventMove     = "entity_move"
	gameEventSwim     = "swim"
	gameEventFlap     = "flap"
	moveTrackFlapTick = 10
)

// moveTrack is the mob's movement tracking state.
type moveTrack struct {
	steps    gameevent.Steps
	nextFlap int32
}

// CanSeeInvisible reports a mob invisibility does not hide players from: BDS gives only
// guardians and elder guardians this.
func (m *Mob) CanSeeInvisible() bool {
	return m.isGuardian()
}

// trackMovement posts the mob's movement game events. Runs: move, after the body moved.
func (m *Mob) trackMovement() {
	if m.states == nil || m.Dead() || m.v.r == nil {
		return
	}
	cfg, t := state.DefaultGameEventMovementTracking(), &m.moveTrack
	if own := m.states.GameEventMovementTracking; own != nil {
		cfg = *own
	}
	pos := m.body.Pos
	at := mgl32.Vec3{pos.X, pos.Y, pos.Z}
	t.steps.Start(at)
	travel := m.body.Travel()
	liquid := travel == physics.TravelWater || travel == physics.TravelLava
	feet := m.v.blocks.Physics(m.v.block(blockOf(pos), 0))
	name := m.rt.Blocks.reg.Name(m.v.block(blockOf(pos), 0))
	climb := feet.Climbable
	held := shape.HoldsFeet(name)
	if !m.body.OnGround && !liquid && !climb && !held {
		if tick := m.ticks; tick >= t.nextFlap {
			t.nextFlap = tick + moveTrackFlapTick
			if cfg.EmitFlap {
				m.postGameEvent(gameEventFlap, pos)
			}
		}
		return
	}
	if !t.steps.Moved(at, liquid || climb || held) {
		return
	}
	switch {
	case liquid:
		if cfg.EmitSwim {
			m.postGameEvent(gameEventSwim, pos)
		}
	case cfg.EmitMove:
		m.postGameEvent(gameEventMove, pos)
	}
}

// noEffect is the level of an effect physics.Body does not have.
const noEffect = -1

// effectsToBody gives the body the effects that change how it moves: Levitation, Slow Falling and
// Jump Boost. Runs: think.
func (m *Mob) effectsToBody() {
	level := func(id int32) int32 {
		if amplifier, ok := m.effects.Amplifier(id); ok {
			return amplifier
		}
		return noEffect
	}
	m.body.Levitation, m.body.JumpBoost = level(effect.Levitation), level(effect.JumpBoost)
	_, m.body.SlowFalling = m.effects.Get(effect.SlowFalling)
}
