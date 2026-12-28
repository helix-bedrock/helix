package villager_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/entityname"

	"github.com/helix-bedrock/helix/actor/mob/villager"
)

// table is a trade table with the vanilla tables' cured discounts.
func table() *state.EconomyTradeTableConfig {
	return &state.EconomyTradeTableConfig{
		CuredDiscount: behavior.Range[int32]{Min: -25, Max: -20}, MaxCuredDiscount: behavior.Range[int32]{Min: -25, Max: -20},
		NearbyCuredDiscount: -20, MaxNearbyCuredDiscount: -200,
	}
}

// TestCured checks a cure lowers both discounts, no lower than the table's most, and what they take off
// a price.
func TestCured(t *testing.T) {
	cfg := table()
	d := villager.Discounts{}.Cured(cfg)
	if d != (villager.Discounts{Low: -25, High: -20}) || d.Cured(cfg) != d {
		t.Errorf("cured once %v, twice %v", d, d.Cured(cfg))
	}
	if got := d.Price(cfg, 0.2); got != -25 {
		t.Errorf("price changes by %d, want -25", got)
	}
	if got := (villager.Discounts{Low: 3, High: -100}).Price(cfg, 1); got != -100 {
		t.Errorf("price of discounts out of bounds changes by %d, want -100", got)
	}
}

// TestNearby checks a villager near a cure: its low discount is set, not added to, and the legacy one
// adds up to its most for a day.
func TestNearby(t *testing.T) {
	cfg := table()
	cfg.MaxCuredDiscount.Min = -100
	if got := (villager.Discounts{Low: -7, High: -3}).Nearby(cfg); got != (villager.Discounts{Low: -45, High: -3}) {
		t.Errorf("near a cure %v", got)
	}
	if d, until := villager.NearbyLegacy(-190, cfg, 100); d != -200 || until != 24100 {
		t.Errorf("legacy discount %d until %d, want -200 until 24100", d, until)
	}
	cure := mgl32.Vec3{0.5, 64, 0.5}
	for _, c := range []struct {
		at   mgl32.Vec3
		near bool
	}{
		{mgl32.Vec3{16.5, 64, -15.5}, true}, {mgl32.Vec3{17.3, 64, 0.5}, false}, {mgl32.Vec3{0.5, 64, -16.5}, false},
		{mgl32.Vec3{0.5, 80, 0.5}, true}, {mgl32.Vec3{0.5, 80.5, 0.5}, false}, {mgl32.Vec3{0.5, 48, 0.5}, true},
	} {
		if got := villager.NearCure(cure, c.at); got != c.near {
			t.Errorf("a villager at %v near a cure at %v: %v, want %v", c.at, cure, got, c.near)
		}
	}
	if !villager.Cures(entityname.ZombieVillager) || !villager.Cures(entityname.ZombieVillagerV2) || villager.Cures(entityname.Zombie) {
		t.Error("only a zombie villager is cured")
	}
}

// TestStandUpSpot checks a villager gets up next to its bed, nearest to where it came from, on a free
// block, and not at all without one.
func TestStandUpSpot(t *testing.T) {
	bed, from := behavior.Pos{Y: 64}, behavior.Vec3{X: 5, Y: 64, Z: 0.5}
	open := func(behavior.Pos) bool { return true }
	if got, ok := villager.StandUpSpot(bed, 1, from, open); !ok || got != (behavior.Pos{X: 2, Y: 64}) {
		t.Errorf("gets up at %v (%v)", got, ok)
	}
	behind := func(p behavior.Pos) bool { return p.X < 0 }
	if got, ok := villager.StandUpSpot(bed, 1, from, behind); !ok || got != (behavior.Pos{X: -1, Y: 64}) {
		t.Errorf("gets up at %v (%v) with only the far side free", got, ok)
	}
	if got, ok := villager.StandUpSpot(bed, 1, from, func(behavior.Pos) bool { return false }); ok {
		t.Errorf("gets up at %v with nothing free", got)
	}
}

// TestShelter checks from when the sky and the rain send it in, and how often a failed trip shows.
func TestShelter(t *testing.T) {
	if villager.Dark(3) || !villager.Dark(4) || villager.Wet(0.2) || !villager.Wet(0.3) {
		t.Error("it goes in at another darkness or rain")
	}
	for fails, want := range map[int32]int{1: 3, 2: 3, 3: 0} {
		if got := villager.FailShows(fails); got != want {
			t.Errorf("failed trip %d shows %d times, want %d", fails, got, want)
		}
	}
}

// TestBellBox checks how far a bell warns.
func TestBellBox(t *testing.T) {
	want := behavior.Box{Min: behavior.Vec3{X: -32, Y: 52, Z: -32}, Max: behavior.Vec3{X: 33, Y: 77, Z: 33}}
	if got := villager.BellBox(behavior.Pos{Y: 64}); got != want {
		t.Errorf("a bell warns in %v, want %v", got, want)
	}
}
