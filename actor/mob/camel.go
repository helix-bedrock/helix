package mob

import (
	"math"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/eventname"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"

	"github.com/helix-bedrock/helix/game/direction"
)

// Steering a mob the server moves for its rider (the camel), matching BDS 1.26.60. A mob
// with minecraft:input_ground_controlled (flag 44) that BDS does not let the rider's client
// predict (only the horse class is) is moved by the server from its controlling rider's
// input each tick:
//
//   - its yaw turns towards the rider's: by the wrapped difference times
//     max(0.18, (45 − min(45, |diff|)) / 90) × 0.7; its pitch is half the rider's;
//   - its move input is the rider's stick: strafe halved, forward as is, backward a quarter;
//   - its speed is its movement attribute, plus 0.1 while the rider sprints and a
//     minecraft:dash_action is off cooldown; its air speed is a tenth of that;
//   - a charged jump the rider lets go of becomes a pending jump scale
//     (0.4 + strength × 0.4 / 90, 1 from 90), and with dash_action on the ground (or in
//     water when can_dash_underwater) the mob dashes: forward by horizontal_momentum ×
//     scale × speed and up by vertical_momentum × scale (× 0.6 on a low-jump block such as
//     honey, + 10% per Jump Boost level). Flag 108 then blocks charging and sprinting until
//     the cooldown ends, when the dash_ready sound plays at the head.
//
// The camel also fires minecraft:start_sitting / minecraft:stop_sitting when its sitting
// or baby state changes (its normal tick), and posts a game event at its body.

// Flags of the dash.
const (
	flagCanDash      = state.FlagCanDash
	flagDashCooldown = protocol.EntityDataFlagHasDashTimeout
)

// steerKeep is how many moves one input of the rider steers.
const steerKeep = 2

// The rider jump's scale: from strength 90 a full jump.
const (
	jumpStrengthFull = 90
	jumpScaleMin     = 0.4
)

// gameEventSitChange is the game event the camel posts when it sits or stands. Not
// confirmed by name against BDS (its table reads as entity_damage, entity_act is the other
// candidate); refine at the end.
const gameEventSitChange = "entity_act"

// steering is what the controlling rider asked of the mob this tick, and the dash state.
type steering struct {
	// fresh counts the moves the rider's last input still steers: it is kept one extra
	// move, so a tick where the mob moves before its rider's input comes does not drop it.
	fresh int8
	// driving is true while a rider steers the mob: its own move, look and body controls
	// then leave its yaw and move input alone, as BDS runs no move control on a vehicle its
	// rider steers.
	driving      bool
	pitch, yaw   float32
	strafe, fwd  float32
	sprint       bool
	jumped       bool
	jumpStrength int32
	// up is the rider holding jump on a mob with minecraft:vertical_movement_action.
	up bool
	// pending is the jump scale waiting to be used, 0 for none.
	pending float32
	// cooldown counts down the dash cooldown, 0 when none runs.
	cooldown int32
	// sitState is sitting + 2 × baby as last seen, -1 before the first tick.
	sitState int8
}

// Steer gives the mob its controlling rider's input for its next move: the rider's pitch
// and yaw, its stick (strafe, forward), whether it sprints, and the jump strength it let go
// of (-1 for none). Only a mob with input_ground_controlled takes it. Runs: the region's
// goroutine, outside the think phase.
func (m *Mob) Steer(pitch, yaw, strafe, forward float32, sprint bool, jumpStrength int32) {
	if !m.flags.Has(state.FlagWASDControlled) && !m.cameraSteered() {
		return
	}
	s := &m.steer
	s.fresh = steerKeep
	s.pitch, s.yaw, s.strafe, s.fwd, s.sprint = pitch, yaw, strafe, forward, sprint
	if jumpStrength >= 0 {
		s.jumped, s.jumpStrength = true, jumpStrength
	}
}

// SteerUp tells a camera-steered mob whether its controlling rider holds jump this tick:
// with minecraft:vertical_movement_action the mob then rises by its vertical_velocity on
// top of its look-driven input. Runs where Steer does.
func (m *Mob) SteerUp(held bool) { m.steer.up = held }

// DashCooling reports that the mob's dash is cooling down: its rider cannot charge a jump.
func (m *Mob) DashCooling() bool { return m.flags.Has(flagDashCooldown) }

// steerMove puts the rider's input in the mob's move. Run in physicsTick before the body
// moves; it returns the air speed to put back after.
func (m *Mob) steerMove() (air float32, steered bool) {
	s := &m.steer
	if s.fresh <= 0 {
		s.pending, s.jumped, s.driving = 0, false, false
		return 0, false
	}
	s.fresh--
	s.driving = true
	if m.cameraSteered() {
		return m.cameraMove()
	}
	diff := direction.WrapTurn(s.yaw - m.yaw)
	turn := max(0.18, (45-min(45, absf(diff)))/90) * 0.7
	m.yaw = direction.WrapTurn(m.yaw + diff*turn)
	m.bodyYaw, m.headYaw = m.yaw, m.yaw
	m.pitch = s.pitch * 0.5
	m.body.Yaw = m.yaw
	fwd := s.fwd
	if fwd <= 0 {
		fwd *= 0.25
	}
	m.body.Input = behavior.Vec3{X: s.strafe * 0.5, Z: fwd}
	dash := m.states != nil && m.states.DashAction != nil
	speed := m.speedAttr.Value()
	if s.sprint && dash && !m.flags.Has(flagDashCooldown) {
		speed += 0.1
	}
	m.speedSetting = speed
	m.body.MovementSpeed = speed
	air = m.body.AirSpeed
	m.body.AirSpeed = speed * 0.1
	if s.jumped {
		s.jumped = false
		if s.jumpStrength < jumpStrengthFull {
			s.pending = jumpScaleMin + float32(s.jumpStrength)*jumpScaleMin/jumpStrengthFull
		} else {
			s.pending = 1
		}
	}
	if dash {
		m.tryDash(m.states.DashAction, speed)
	}
	return air, true
}

// cameraSteered reports that the mob's rider steers it with its camera
// (free_camera_controlled): it swims where the rider looks.
func (m *Mob) cameraSteered() bool {
	return m.flags.Has(state.FlagWASDFreeCameraControlled) && m.states != nil && m.states.FreeCameraControlled != nil
}

// cameraMove is steerMove for a camera-steered mob: it faces the way its rider looks, and
// the rider's forward input is split by the pitch into a level and an up or down part.
func (m *Mob) cameraMove() (air float32, steered bool) {
	s, c := &m.steer, m.states.FreeCameraControlled
	m.yaw = direction.WrapTurn(s.yaw)
	m.bodyYaw, m.headYaw = m.yaw, m.yaw
	m.pitch = s.pitch
	m.body.Yaw = m.yaw
	fwd := s.fwd
	if fwd < 0 {
		fwd *= c.BackwardsMovementModifier
	}
	ps, pc := math.Sincos(direction.Radians(float64(s.pitch)))
	m.body.Input = behavior.Vec3{X: s.strafe * c.StrafeSpeedModifier, Y: -float32(ps) * fwd, Z: float32(pc) * fwd}
	if v := m.states.VerticalMovementAction; v != nil && s.up && m.flags.Has(state.FlagCanUseVerticalMovementAction) {
		m.body.Input.Y += v.VerticalVelocity
	}
	if s.jumped {
		s.jumped = false
		if s.jumpStrength < jumpStrengthFull {
			s.pending = jumpScaleMin + float32(s.jumpStrength)*jumpScaleMin/jumpStrengthFull
		} else {
			s.pending = 1
		}
	}
	if d := m.states.DashAction; d != nil {
		m.tryDash(d, m.speedAttr.Value())
	}
	return m.body.AirSpeed, true
}

// tryDash dashes when a jump is pending and the dash may run.
func (m *Mob) tryDash(d *state.DashActionConfig, speed float32) {
	s := &m.steer
	if s.pending <= 0 || !m.flags.Has(flagCanDash) || m.flags.Has(flagDashCooldown) {
		return
	}
	if !m.body.OnGround && (!d.CanDashUnderwater || !m.body.WasInWater) {
		return
	}
	f := float32(1)
	if _, low := m.body.LowJumpBlock(physWorld{&m.v}); low {
		f = 0.6
	}
	vy := f
	if a := m.body.JumpBoost; a >= 0 {
		vy = f + f*0.1*float32(a+1)
	}
	h := d.HorizontalMomentum * s.pending * speed
	if m.cameraSteered() {
		// A mount steered by its rider's camera dashes the way the rider looks, up and down too.
		ps, pc := math.Sincos(direction.Radians(float64(s.pitch)))
		m.body.Vel.Y += -float32(ps) * h
		h *= float32(pc)
	}
	sin, cos := math.Sincos(direction.Radians(float64(m.yaw)))
	m.body.Vel.X += -float32(sin) * h
	m.body.Vel.Z += float32(cos) * h
	m.body.Vel.Y += d.VerticalMomentum * s.pending * vy
	s.pending = 0
	m.SetFlag(flagDashCooldown, true)
	s.cooldown = d.Cooldown
}

// dashTick runs the dash cooldown each tick.
func (m *Mob) dashTick() {
	s := &m.steer
	if s.cooldown > 0 {
		s.cooldown--
		if s.cooldown <= 1 {
			s.cooldown = 0
			m.PlaySoundAt(soundDashReady, m.Head())
			m.SetFlag(flagDashCooldown, false)
		}
	} else if m.flags.Has(flagDashCooldown) {
		// A loaded mob keeps the flag but not the timer.
		m.SetFlag(flagDashCooldown, false)
	}
}

// camelSitTick runs the camel's sitting events when it sits down, gets up or grows. Runs: think.
func (m *Mob) camelSitTick() {
	s := &m.steer
	var st int8
	if m.flags.Has(behavior.FlagSitting) {
		st = 1
	}
	if m.flags.Has(behavior.FlagBaby) {
		st += 2
	}
	if st == s.sitState {
		return
	}
	s.sitState = st
	if st&1 != 0 {
		m.Event(eventname.StartSitting, behavior.NoID)
	} else {
		m.Event(eventname.StopSitting, behavior.NoID)
	}
	m.postGameEvent(gameEventSitChange, m.bodyCentre())
}

// The level sound events played here, by number.
var (
	// soundDashReady is the dash ready sound.
	soundDashReady = soundNumber(packet.SoundEventDashReady)
)
