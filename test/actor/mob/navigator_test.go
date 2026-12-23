package mob_test

import (
	"testing"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/nav"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/internal/inside"
)

// TestPathStep checks that a path steps up at least a jump, and by the base value of a
// variable step also while the step in use is the lower one of a mob that cannot jump.
func TestPathStep(t *testing.T) {
	_, in := mob.InsideMob(inside.Open(), mob.Bare{})
	in.Body.MaxAutoStep = 0.5625
	if got := in.PathStep(); got != mob.MinPathStep {
		t.Errorf("a normal mob steps %v, want %v", got, mob.MinPathStep)
	}
	*in.States = &state.Set{VariableMaxAutoStep: &state.VariableMaxAutoStepConfig{Base: 1.5625, Controlled: 1.0625, JumpPrevented: 0.5625}}
	if got := in.PathStep(); got != 1.5625 {
		t.Errorf("a variable step gives %v, want its base 1.5625", got)
	}
}

// TestPathTarget checks that a flier paths to the middle of its target and a walker to the
// target's feet.
func TestPathTarget(t *testing.T) {
	cow, cowIn := mob.InsideMob(inside.Open(), mob.Bare{})
	cowIn.Body.Pos = behavior.Vec3{X: 3, Y: 64, Z: 5}
	cowIn.Body.Box.Min, cowIn.Body.Box.Max = behavior.Vec3{X: 2.5, Y: 64, Z: 4.5}, behavior.Vec3{X: 3.5, Y: 65.3, Z: 5.5}
	_, in := mob.InsideMob(inside.Open(), mob.Bare{})
	if got := in.PathTarget(cow); got != cowIn.Body.Pos {
		t.Errorf("a walker goes to %v, want the feet %v", got, cowIn.Body.Pos)
	}
	in.Flags.Set(nav.ActorCanFly, true)
	if got := in.PathTarget(cow); !near(got.X, 3) || !near(got.Y, 64.65) || !near(got.Z, 5) {
		t.Errorf("a flier goes to %v, want 3 64.65 5", got)
	}
}

// TestAsPlainWalker checks what a goal's question about one node keeps of the mob: its size,
// but none of its abilities.
func TestAsPlainWalker(t *testing.T) {
	s := path.Settings{
		Width: 0.6, Swim: true, Fly: true, LavaWalker: true, LavaComponent: true, DoorOpener: true, DoorBreaker: true,
		MobGriefing: true, StepHeight: mob.MinPathStep, Path: &path.PreferredPath{}, InWater: true,
	}
	mob.AsPlainWalker(&s)
	if s.Swim || s.Fly || !s.Walk || s.LavaWalker || s.LavaComponent || s.DoorOpener || s.DoorBreaker || s.MobGriefing || s.StepHeight != 0 || s.Path != nil {
		t.Errorf("abilities left: %+v", s)
	}
	if s.Width != 0.6 || !s.InWater {
		t.Errorf("size or water lost: %+v", s)
	}
}
