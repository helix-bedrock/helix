package circuit_test

import (
	"testing"

	"github.com/helix-bedrock/helix/block/circuit"
)

// Numbers that would stop something working are brought back in range.
func TestSettingsBringNumbersInRange(t *testing.T) {
	c := circuit.DefaultConfig()
	c.Interval, c.Lamp.OffDelay, c.Piston.Step, c.Tripwire.HookReach = 0, -3, 2, circuit.HookReachLimit+1
	c.TNT.BlastFuseMin, c.TNT.BlastFuseMax = 40, 10
	got := circuit.NewSettings(c).Get()
	if got.Interval != 1 || got.Lamp.OffDelay != circuit.MinTicks || got.Piston.Step != circuit.DefaultConfig().Piston.Step || got.Tripwire.HookReach != circuit.HookReachLimit {
		t.Errorf("not in range: %+v", got)
	}
	if got.TNT.BlastFuseMax < got.TNT.BlastFuseMin {
		t.Errorf("fuse range %d to %d", got.TNT.BlastFuseMin, got.TNT.BlastFuseMax)
	}
}
