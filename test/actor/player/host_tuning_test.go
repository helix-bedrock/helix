package player_test

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// tunedWorld is a world where a plugin set the default armour at boot.
func tunedWorld(t *testing.T) *playertest.World {
	t.Helper()
	return playertest.Open(t, player.Start{Register: func(s *player.Setup) {
		if err := s.SetTuning(player.TuneArmor, 5); err != nil {
			t.Fatal(err)
		}
	}})
}

// TestTuningLevels walks one number through all its levels and back: the player's
// value wins over the server's, and clearing each drops to the next.
func TestTuningLevels(t *testing.T) {
	t.Parallel()
	w := tunedWorld(t)
	p, h := w.Player, w.Host
	hurt, jump := p.Tuning(player.TuneHurtTicks), p.Tuning(player.TuneExhaustJump)
	if jump == 0 {
		t.Error("no exhaustion from the player definition")
	}
	if got := p.Tuning(player.TuneArmor); got != 5 {
		t.Fatalf("default = %v", got)
	}
	h.SetTuning(nil, player.TuneArmor, 7)
	if got := p.Tuning(player.TuneArmor); got != 7 {
		t.Errorf("server = %v", got)
	}
	// Zero is a value, not "none".
	p.SetTuning(player.TuneArmor, 0)
	if got := p.Tuning(player.TuneArmor); got != 0 || !p.HasTuning(player.TuneArmor) {
		t.Errorf("player = %v", got)
	}
	p.ClearTuning(player.TuneArmor)
	if got := p.Tuning(player.TuneArmor); got != 7 || p.HasTuning(player.TuneArmor) {
		t.Errorf("player cleared = %v", got)
	}
	h.ClearTuning(nil, player.TuneArmor)
	if got := p.Tuning(player.TuneArmor); got != 5 {
		t.Errorf("server cleared = %v", got)
	}
	p.SetTuning(player.TuneArmor, 1)
	p.SetTuning(player.TuneHurtTicks, 1)
	p.ClearAllTuning()
	if p.Tuning(player.TuneArmor) != 5 || p.Tuning(player.TuneHurtTicks) != hurt {
		t.Error("clear all kept a value")
	}
	h.SetTuning(nil, player.TuneExhaustJump, 9)
	h.ClearAllTuning(nil)
	if got := p.Tuning(player.TuneExhaustJump); got != jump {
		t.Errorf("exhaustion of a jump = %v, want the player definition's %v", got, jump)
	}
}

// TestTuningRefused keeps bad numbers and unknown Tunes out.
func TestTuningRefused(t *testing.T) {
	t.Parallel()
	w := tunedWorld(t)
	p, h := w.Player, w.Host
	for _, v := range []float32{float32(math.NaN()), float32(math.Inf(1))} {
		if p.SetTuning(player.TuneArmor, v) || h.SetTuning(nil, player.TuneArmor, v) {
			t.Errorf("%v was taken", v)
		}
	}
	if p.SetTuning(w.HostIn.TuneCount, 1) || p.SetTuning(-1, 1) || p.Tuning(w.HostIn.TuneCount) != 0 {
		t.Error("an unknown Tune was taken")
	}
	p.ClearTuning(w.HostIn.TuneCount)
	h.ClearTuning(nil, -1)
}

// TestTuningChangesDamage checks armour numbers reach the sum, and that the player's
// own takes away what it wears.
func TestTuningChangesDamage(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	p := w.Player
	afterArmor := func() float32 {
		h := player.NewHit(p, 10, player.DamageSource{Cause: player.DamageEntityAttack})
		w.HostIn.Systems().HitParts(h)
		return h.Damage()
	}
	vanilla := afterArmor()
	p.SetTuning(player.TuneArmor, 10)
	if got := afterArmor(); got >= vanilla {
		t.Errorf("more armour: %v, was %v", got, vanilla)
	}
	p.ClearTuning(player.TuneArmor)
	if got := afterArmor(); got != vanilla {
		t.Errorf("cleared: %v, was %v", got, vanilla)
	}
	p.SetTuning(player.TuneKnockbackPush, 0)
	p.SetTuning(player.TuneKnockbackLift, 0)
	attacker, _ := w.Join(t, p.Entity().Position().Add(mgl32.Vec3{1, 0, 0}), nil)
	w.Run(func(*world.Region) {
		p.SetVelocity(mgl32.Vec3{})
		w.HostIn.Systems().Knockback(p, attacker, 0)
		if v := p.Velocity(); v[0] != 0 || v[1] != 0 {
			t.Errorf("no knockback = %v", v)
		}
	})
}

// BenchmarkTuning reads a number the way a tick does.
func BenchmarkTuning(b *testing.B) {
	p := playertest.Open(b, player.Start{}).Player
	p.SetTuning(player.TuneArmor, 1)
	b.ReportAllocs()
	for b.Loop() {
		_ = p.Tuning(player.TuneArmor)
		_ = p.Tuning(player.TuneHurtTicks)
	}
}
