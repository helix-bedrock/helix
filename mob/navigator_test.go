package mob

import (
	"testing"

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
