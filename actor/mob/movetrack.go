package mob

import (
	"math"

	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/entity/physics"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
)

// Movement game events (minecraft:game_event_movement_tracking), as BDS 1.21.3 posts them
// each tick for a living mob that has the component:
//   - on the ground, in a liquid, climbing, in scaffolding, powder snow or cobweb it adds
//     its move to a distance: 3 times the horizontal distance, plus 3 times the vertical one
//     when in a liquid or climbing. Each time the distance reaches the next step (one more
//     than it then is), it posts swim in a liquid or entity_move otherwise.
//   - anywhere else (in the air) it posts flap every 10 ticks.
const (
	gameEventMove     = "entity_move"
	gameEventSwim     = "swim"
	gameEventFlap     = "flap"
	moveTrackScale    = 9
	moveTrackFlapTick = 10
)

// moveTrack is the mob's movement tracking state.
type moveTrack struct {
	started  bool
	last     path.Vec3
	walked   float32
	nextStep float32
	nextFlap int32
}

// CanSeeInvisible reports a mob invisibility does not hide players from: BDS gives only
// guardians and elder guardians this.
func (m *Mob) CanSeeInvisible() bool {
	return m.typ == entityname.Guardian || m.typ == entityname.ElderGuardian
}

// trackMovement posts the mob's movement game events. Runs: move, after the body moved.
func (m *Mob) trackMovement() {
	if m.states == nil || m.states.GameEventMovementTracking == nil || m.Dead() || m.v.r == nil {
		return
	}
	cfg, t := m.states.GameEventMovementTracking, &m.moveTrack
	pos := m.body.Pos
	if !t.started {
		t.started, t.last = true, pos
	}
	travel := m.body.Travel()
	liquid := travel == physics.TravelWater || travel == physics.TravelLava
	feet := m.v.blocks.Physics(m.v.block(blockOf(pos), 0))
	name := m.rt.Blocks.reg.Name(m.v.block(blockOf(pos), 0))
	climb := feet.Climbable
	sticky := name == blockname.PowderSnow || name == blockname.Web || name == blockname.Scaffolding
	if !m.body.OnGround && !liquid && !climb && !sticky {
		if tick := m.ticks; tick >= t.nextFlap {
			t.nextFlap = tick + moveTrackFlapTick
			if cfg.EmitFlap {
				m.postGameEvent(gameEventFlap, pos)
			}
		}
		return
	}
	var up float32
	if liquid || climb || sticky {
		up = moveTrackScale
	}
	dx, dy, dz := pos.X-t.last.X, pos.Y-t.last.Y, pos.Z-t.last.Z
	t.walked += float32(math.Sqrt(float64((dx*dx+dz*dz)*moveTrackScale + up*dy*dy)))
	t.last = pos
	if t.walked < t.nextStep {
		return
	}
	t.nextStep = t.walked + 1
	switch {
	case liquid:
		if cfg.EmitSwim {
			m.postGameEvent(gameEventSwim, pos)
		}
	case cfg.EmitMove:
		m.postGameEvent(gameEventMove, pos)
	}
}
