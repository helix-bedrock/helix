package sculk_test

import (
	"math/rand/v2"
	"testing"

	"github.com/helix-bedrock/helix/block/sculk"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
)

// The fake level's blocks.
const (
	fakeAir uint32 = iota
	fakeStone
	fakeSculk
	fakeCatalyst
	fakeSensor
	fakeShrieker
	fakeWater
	fakeMoving
	fakeVein0 uint32 = 100
)

// fakeSculkLevel is a map world for the spreader: unset blocks are air, stone and sculk are
// sturdy, stone is replaceable.
type fakeSculkLevel struct {
	blocks map[cube.Pos]uint32
	events []int32
	// frozen are the positions whose chunk does not tick.
	frozen map[cube.Pos]bool
}

func (l *fakeSculkLevel) Block(pos cube.Pos) (uint32, bool) { return l.blocks[pos], true }
func (l *fakeSculkLevel) Ticking(pos cube.Pos) bool         { return !l.frozen[pos] }
func (l *fakeSculkLevel) Set(pos cube.Pos, b uint32, _ bool) {
	l.blocks[pos] = b
}
func (l *fakeSculkLevel) Sturdy(b uint32, _ cube.Face) bool    { return b == fakeStone || b == fakeSculk }
func (l *fakeSculkLevel) Regrowable(b uint32) bool             { return b == fakeAir || b == fakeWater }
func (l *fakeSculkLevel) Replaceable(b uint32) bool            { return b == fakeStone }
func (l *fakeSculkLevel) Growth(b uint32) bool                 { return b == fakeSensor || b == fakeShrieker }
func (l *fakeSculkLevel) Sound(cube.Pos, string, uint32)       {}
func (l *fakeSculkLevel) CursorEvent(id int32, _ sculk.Cursor) { l.events = append(l.events, id) }

// fakeSculkBlocks are the spreader's states for the fake level.
func fakeSculkBlocks() *sculk.Blocks {
	sb := &sculk.Blocks{Sculk: fakeSculk, Catalyst: fakeCatalyst, Sensor: fakeSensor, Shrieker: fakeShrieker,
		MovingBlock: fakeMoving, AirState: fakeAir, WaterState: fakeWater, VeinBits: map[uint32]int32{}}
	for bits := range uint32(64) {
		sb.Veins[bits] = fakeVein0 + bits
		sb.VeinBits[fakeVein0+bits] = int32(bits)
	}
	return sb
}

// testRand is a seeded random for the spreader.
func testRand(seed uint64) *rand.Rand { return rand.New(rand.NewPCG(seed, seed)) } //nolint:gosec // test randomness

// TestSculkAddCursors checks charge splits into cursors of at most 1000, at most 32.
func TestSculkAddCursors(t *testing.T) {
	var sp sculk.Spreader
	sp.AddCursors(cube.Pos{1, 2, 3}, 2500)
	if len(sp.Cursors) != 3 || sp.Cursors[0].Charge != 1000 || sp.Cursors[2].Charge != 500 {
		t.Fatalf("2500 split %+v", sp.Cursors)
	}
	c := sp.Cursors[0]
	if c.Update != 0 || c.Decay != 1 || c.Faces != sculk.FacesNone {
		t.Fatalf("new cursor %+v", c)
	}
	sp.AddCursors(cube.Pos{}, 100000)
	if len(sp.Cursors) != sculk.MaxCursors {
		t.Fatalf("%d cursors, want %d", len(sp.Cursors), sculk.MaxCursors)
	}
}

// TestSculkMerge checks cursors on one block always merge, charges capped at 1000, keeping the
// lower decay delay.
func TestSculkMerge(t *testing.T) {
	var sp sculk.Spreader
	p := cube.Pos{0, 1, 0}
	sp.Keep(sculk.Cursor{Pos: p, Charge: 300, Decay: 1})
	sp.Keep(sculk.Cursor{Pos: p, Charge: 200, Decay: 0})
	sp.Keep(sculk.Cursor{Pos: p, Charge: 600, Decay: 1})
	if len(sp.Next) != 1 || sp.Next[0].Charge != 1000 || sp.Next[0].Decay != 0 {
		t.Fatalf("merged %+v", sp.Next)
	}
}

// TestSculkCursorOnAirLives checks a cursor on air with no sculk or vein near keeps its charge
// and block for good, sending the charge event each time.
func TestSculkCursorOnAirLives(t *testing.T) {
	l := &fakeSculkLevel{blocks: map[cube.Pos]uint32{}}
	sb := fakeSculkBlocks()
	var sp sculk.Spreader
	sp.AddCursors(cube.Pos{0, 10, 0}, 30)
	rnd := testRand(2)
	for range 100 {
		sp.Update(l, sb, cube.Pos{}, rnd)
	}
	if len(sp.Cursors) != 1 || sp.Cursors[0].Charge != 30 || sp.Cursors[0].Pos != (cube.Pos{0, 10, 0}) {
		t.Fatalf("air cursor %+v", sp.Cursors)
	}
	for _, e := range l.events {
		if e != packet.LevelEventSculkCharge {
			t.Fatalf("event %d from a live cursor", e)
		}
	}
	if len(l.events) != 100 {
		t.Fatalf("%d charge events, want 100", len(l.events))
	}
}

// TestSculkCursorSpreads checks a death's cursor on a stone floor: in its first act it lays a
// vein at the mob's feet, the vein turns the stone under it into sculk, veins spread from it and
// the cursor moves onto sculk or a vein, to act again 2 ticks on; it dies when its charge is used and sends the pop event.
func TestSculkCursorSpreads(t *testing.T) {
	l := &fakeSculkLevel{blocks: map[cube.Pos]uint32{}}
	for x := -6; x <= 6; x++ {
		for z := -6; z <= 6; z++ {
			l.blocks[cube.Pos{x, 0, z}] = fakeStone
		}
	}
	sb := fakeSculkBlocks()
	var sp sculk.Spreader
	sp.AddCursors(cube.Pos{0, 1, 0}, 5)
	rnd := testRand(1)
	sp.Update(l, sb, cube.Pos{3, 1, 3}, rnd)
	if l.blocks[cube.Pos{0, 0, 0}] != fakeSculk {
		t.Fatalf("stone under the feet not sculk: %d", l.blocks[cube.Pos{0, 0, 0}])
	}
	if len(sp.Cursors) != 1 || sb.Kind(l.blocks[sp.Cursors[0].Pos]) == sculk.KindOther || sp.Cursors[0].Charge != 4 || sp.Cursors[0].Update != 1 {
		t.Fatalf("after one tick %+v", sp.Cursors)
	}
	for range 200 {
		sp.Update(l, sb, cube.Pos{3, 1, 3}, rnd)
	}
	if len(sp.Cursors) != 0 {
		t.Fatalf("5 charge still alive after 200 ticks: %+v", sp.Cursors)
	}
	popped := false
	for _, e := range l.events {
		popped = popped || e == 2038
	}
	if !popped {
		t.Fatal("no pop event")
	}
}

// TestSculkCursorWaitsUntilTicking checks a cursor on a chunk that is loaded but does not tick
// keeps its charge, delay and block, as on BDS, and spreads once the chunk ticks.
func TestSculkCursorWaitsUntilTicking(t *testing.T) {
	l := &fakeSculkLevel{blocks: map[cube.Pos]uint32{}, frozen: map[cube.Pos]bool{{0, 1, 0}: true}}
	for x := -6; x <= 6; x++ {
		for z := -6; z <= 6; z++ {
			l.blocks[cube.Pos{x, 0, z}] = fakeStone
		}
	}
	sb := fakeSculkBlocks()
	var sp sculk.Spreader
	sp.AddCursors(cube.Pos{0, 1, 0}, 5)
	rnd := testRand(1)
	for range 20 {
		sp.Update(l, sb, cube.Pos{3, 1, 3}, rnd)
	}
	if len(sp.Cursors) != 1 || sp.Cursors[0].Charge != 5 || sp.Cursors[0].Update != 0 || sp.Cursors[0].Pos != (cube.Pos{0, 1, 0}) {
		t.Fatalf("frozen cursor %+v", sp.Cursors)
	}
	if l.blocks[cube.Pos{0, 0, 0}] != fakeStone {
		t.Fatal("a cursor in a chunk that does not tick spread")
	}
	clear(l.frozen)
	sp.Update(l, sb, cube.Pos{3, 1, 3}, rnd)
	if l.blocks[cube.Pos{0, 0, 0}] != fakeSculk {
		t.Fatal("the cursor did not spread once its chunk ticked")
	}
}

// TestSculkGrowsShriekerNoSummon checks growth on sculk far from the catalyst: a sensor or
// a shrieker that cannot summon, paying 10 charge, never more than 3 near.
func TestSculkGrowsShriekerNoSummon(t *testing.T) {
	sb := fakeSculkBlocks()
	shrieker := false
	for seed := uint64(0); seed < 400 && !shrieker; seed++ {
		l := &fakeSculkLevel{blocks: map[cube.Pos]uint32{{10, 0, 0}: fakeSculk}}
		c := &sculk.Cursor{Pos: cube.Pos{10, 0, 0}, Charge: 50, Decay: 1}
		got := sb.SculkUseCharge(l, c, cube.Pos{}, testRand(seed))
		switch l.blocks[cube.Pos{10, 1, 0}] {
		case fakeShrieker:
			shrieker = true
			fallthrough
		case fakeSensor:
			if got != 40 {
				t.Fatalf("growth left %d charge, want 40", got)
			}
		}
	}
	if !shrieker {
		t.Fatal("no shrieker in 400 rolls")
	}
	if sb.Shrieker != fakeShrieker {
		t.Fatal("catalyst growth is not the can_summon false shrieker")
	}
	l := &fakeSculkLevel{blocks: map[cube.Pos]uint32{{9, 1, 0}: fakeSensor, {11, 1, 1}: fakeSensor, {10, 2, 2}: fakeShrieker}}
	for seed := range uint64(200) {
		c := &sculk.Cursor{Pos: cube.Pos{10, 0, 0}, Charge: 50, Decay: 1}
		sb.SculkUseCharge(l, c, cube.Pos{}, testRand(seed))
		if l.blocks[cube.Pos{10, 1, 0}] != fakeAir {
			t.Fatal("grew with 3 growths near")
		}
	}
}

// TestSculkStates checks against the vanilla registry: the grown shrieker has can_summon false
// and every vein state has its face bits.
func TestSculkStates(t *testing.T) {
	reg := regtest.Vanilla(t)
	sb := sculk.NewBlocks(reg.Blocks)
	if sb == nil {
		t.Fatal("no sculk blocks")
	}
	states := reg.Blocks.States(sb.Shrieker)
	if reg.Blocks.Name(sb.Shrieker) != blockname.SculkShrieker || states[statename.CanSummon] != uint8(0) {
		t.Fatalf("grown shrieker %s %v", reg.Blocks.Name(sb.Shrieker), states)
	}
	if sb.IsVein(sb.Sculk) || !sb.IsVein(sb.Veins[63]) || sb.VeinBits[sb.Veins[5]] != 5 {
		t.Fatal("vein states wrong")
	}
}
