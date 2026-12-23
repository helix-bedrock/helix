package mob

import (
	"testing"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/nav"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/entity/state"
)

// TestPathStep checks that a path steps up at least a jump, and by the base value of a
// variable step also while the step in use is the lower one of a mob that cannot jump.
func TestPathStep(t *testing.T) {
	m := &Mob{}
	m.body.MaxAutoStep = 0.5625
	if got := m.pathStep(); got != minPathStep {
		t.Errorf("a normal mob steps %v, want %v", got, minPathStep)
	}
	m.states = &state.Set{VariableMaxAutoStep: &state.VariableMaxAutoStepConfig{Base: 1.5625, Controlled: 1.0625, JumpPrevented: 0.5625}}
	if got := m.pathStep(); got != 1.5625 {
		t.Errorf("a variable step gives %v, want its base 1.5625", got)
	}
}

// TestPathTarget checks that a flier paths to the middle of its target and a walker to the
// target's feet.
func TestPathTarget(t *testing.T) {
	cow := &Mob{}
	cow.body.Pos = behavior.Vec3{X: 3, Y: 64, Z: 5}
	cow.body.Box.Min, cow.body.Box.Max = behavior.Vec3{X: 2.5, Y: 64, Z: 4.5}, behavior.Vec3{X: 3.5, Y: 65.3, Z: 5.5}
	m := &Mob{}
	if got := m.pathTarget(cow); got != cow.body.Pos {
		t.Errorf("a walker goes to %v, want the feet %v", got, cow.body.Pos)
	}
	m.flags.Set(nav.ActorCanFly, true)
	if got := m.pathTarget(cow); !near(got.X, 3) || !near(got.Y, 64.65) || !near(got.Z, 5) {
		t.Errorf("a flier goes to %v, want 3 64.65 5", got)
	}
}

// TestAsPlainWalker checks what a goal's question about one node keeps of the mob: its size,
// but none of its abilities.
func TestAsPlainWalker(t *testing.T) {
	s := path.Settings{
		Width: 0.6, Swim: true, Fly: true, LavaWalker: true, LavaComponent: true, DoorOpener: true, DoorBreaker: true,
		MobGriefing: true, StepHeight: minPathStep, Path: &path.PreferredPath{}, InWater: true,
	}
	asPlainWalker(&s)
	if s.Swim || s.Fly || !s.Walk || s.LavaWalker || s.LavaComponent || s.DoorOpener || s.DoorBreaker || s.MobGriefing || s.StepHeight != 0 || s.Path != nil {
		t.Errorf("abilities left: %+v", s)
	}
	if s.Width != 0.6 || !s.InWater {
		t.Errorf("size or water lost: %+v", s)
	}
}
