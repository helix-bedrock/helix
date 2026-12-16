package player

import (
	"math/rand/v2"
	"testing"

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
}

func (l *fakeSculkLevel) block(pos cube.Pos) (uint32, bool) { return l.blocks[pos], true }
func (l *fakeSculkLevel) set(pos cube.Pos, b uint32, _ bool) {
	l.blocks[pos] = b
}
func (l *fakeSculkLevel) sturdy(b uint32, _ cube.Face) bool { return b == fakeStone || b == fakeSculk }
func (l *fakeSculkLevel) regrowable(b uint32) bool          { return b == fakeAir || b == fakeWater }
func (l *fakeSculkLevel) replaceable(b uint32) bool         { return b == fakeStone }
func (l *fakeSculkLevel) growth(b uint32) bool              { return b == fakeSensor || b == fakeShrieker }
func (l *fakeSculkLevel) sound(cube.Pos, string, uint32)    {}
func (l *fakeSculkLevel) event(_ cube.Pos, id, _ int32)     { l.events = append(l.events, id) }

// fakeSculkBlocks are the spreader's states for the fake level.
func fakeSculkBlocks() *sculkBlocks {
	sb := &sculkBlocks{sculk: fakeSculk, catalyst: fakeCatalyst, sensor: fakeSensor, shrieker: fakeShrieker,
		movingBlock: fakeMoving, air: fakeAir, water: fakeWater, veinBits: map[uint32]uint8{}}
	for bits := range uint32(64) {
		sb.veins[bits] = fakeVein0 + bits
		sb.veinBits[fakeVein0+bits] = uint8(bits)
	}
	return sb
}

// testRand is a seeded random for the spreader.
func testRand(seed uint64) *rand.Rand { return rand.New(rand.NewPCG(seed, seed)) } //nolint:gosec // test randomness

// TestSculkAddCursors checks charge splits into cursors of at most 1000, at most 32.
func TestSculkAddCursors(t *testing.T) {
	var sp sculkSpreader
	sp.addCursors(cube.Pos{1, 2, 3}, 2500)
	if len(sp.cursors) != 3 || sp.cursors[0].charge != 1000 || sp.cursors[2].charge != 500 {
		t.Fatalf("2500 split %+v", sp.cursors)
	}
	c := sp.cursors[0]
	if c.update != 0 || c.decay != 1 || c.faces != cursorFacesNone {
		t.Fatalf("new cursor %+v", c)
	}
	sp.addCursors(cube.Pos{}, 100000)
	if len(sp.cursors) != sculkMaxCursors {
		t.Fatalf("%d cursors, want %d", len(sp.cursors), sculkMaxCursors)
	}
}

// TestSculkMerge checks cursors on one block merge while the sum fits 1000, keeping the lower
// decay delay.
func TestSculkMerge(t *testing.T) {
	var sp sculkSpreader
	p := cube.Pos{0, 1, 0}
	sp.keep(sculkCursor{pos: p, charge: 300, decay: 1})
	sp.keep(sculkCursor{pos: p, charge: 200, decay: 0})
	sp.keep(sculkCursor{pos: p, charge: 600, decay: 1})
	if len(sp.next) != 2 || sp.next[0].charge != 500 || sp.next[0].decay != 0 || sp.next[1].charge != 600 {
		t.Fatalf("merged %+v", sp.next)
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
	var sp sculkSpreader
	sp.addCursors(cube.Pos{0, 1, 0}, 5)
	rnd := testRand(1)
	sp.update(l, sb, cube.Pos{3, 1, 3}, rnd)
	if l.blocks[cube.Pos{0, 0, 0}] != fakeSculk {
		t.Fatalf("stone under the feet not sculk: %d", l.blocks[cube.Pos{0, 0, 0}])
	}
	if len(sp.cursors) != 1 || sb.kind(l.blocks[sp.cursors[0].pos]) == sculkDefault || sp.cursors[0].charge != 4 || sp.cursors[0].update != 1 {
		t.Fatalf("after one tick %+v", sp.cursors)
	}
	for range 200 {
		sp.update(l, sb, cube.Pos{3, 1, 3}, rnd)
	}
	if len(sp.cursors) != 0 {
		t.Fatalf("5 charge still alive after 200 ticks: %+v", sp.cursors)
	}
	popped := false
	for _, e := range l.events {
		popped = popped || e == 2038
	}
	if !popped {
		t.Fatal("no pop event")
	}
}

// TestSculkGrowsShriekerNoSummon checks growth on sculk far from the catalyst: a sensor or
// a shrieker that cannot summon, paying 10 charge, never more than 3 near.
func TestSculkGrowsShriekerNoSummon(t *testing.T) {
	sb := fakeSculkBlocks()
	shrieker := false
	for seed := uint64(0); seed < 400 && !shrieker; seed++ {
		l := &fakeSculkLevel{blocks: map[cube.Pos]uint32{{10, 0, 0}: fakeSculk}}
		c := &sculkCursor{pos: cube.Pos{10, 0, 0}, charge: 50, decay: 1}
		got := sb.sculkUseCharge(l, c, cube.Pos{}, testRand(seed))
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
	if sb.shrieker != fakeShrieker {
		t.Fatal("catalyst growth is not the can_summon false shrieker")
	}
	l := &fakeSculkLevel{blocks: map[cube.Pos]uint32{{9, 1, 0}: fakeSensor, {11, 1, 1}: fakeSensor, {10, 2, 2}: fakeShrieker}}
	for seed := range uint64(200) {
		c := &sculkCursor{pos: cube.Pos{10, 0, 0}, charge: 50, decay: 1}
		sb.sculkUseCharge(l, c, cube.Pos{}, testRand(seed))
		if l.blocks[cube.Pos{10, 1, 0}] != fakeAir {
			t.Fatal("grew with 3 growths near")
		}
	}
}

// TestCatalystSaveLoad checks cursors survive a save and load.
func TestCatalystSaveLoad(t *testing.T) {
	h := &Host{}
	e := h.newSculkCatalyst()
	e.spread.addCursors(cube.Pos{4, 5, 6}, 1200)
	e.spread.cursors[1].faces = 3
	back := h.loadSculkCatalyst(e.SaveData(cube.Pos{1, 2, 3}))
	if len(back.spread.cursors) != 2 || back.spread.cursors[0].charge != 1000 || back.spread.cursors[1].charge != 200 ||
		back.spread.cursors[1].faces != 3 || back.spread.cursors[0].pos != (cube.Pos{4, 5, 6}) {
		t.Fatalf("reloaded %+v", back.spread.cursors)
	}
}

// TestSculkTakenDropsNoExperience checks a death a catalyst took drops no experience (the
// mob has no host, so dropping any would fail).
func TestSculkTakenDropsNoExperience(t *testing.T) {
	m := &Mob{sculkTaken: true, deathXP: 7, deathXPSet: true}
	m.dropExperience(nil)
}

// TestSculkCatalystStates checks against the vanilla registry: the catalyst's grown shrieker
// has can_summon false, and the bloom state the catalyst sets and its tick clears exists.
func TestSculkCatalystStates(t *testing.T) {
	h := testPlayer(t).s
	sb := newSculkBlocks(h.reg.Blocks)
	if sb == nil {
		t.Fatal("no sculk blocks")
	}
	states := h.reg.Blocks.States(sb.shrieker)
	if h.reg.Blocks.Name(sb.shrieker) != blockname.SculkShrieker || states[statename.CanSummon] != uint8(0) {
		t.Fatalf("grown shrieker %s %v", h.reg.Blocks.Name(sb.shrieker), states)
	}
	if sb.isVein(sb.sculk) || !sb.isVein(sb.veins[63]) || sb.veinBits[sb.veins[5]] != 5 {
		t.Fatal("vein states wrong")
	}
	on := h.withState(sb.catalyst, statename.Bloom, uint8(1))
	if on == sb.catalyst || h.reg.Blocks.States(on)[statename.Bloom] != uint8(1) {
		t.Fatalf("bloom state %v", h.reg.Blocks.States(on))
	}
	if h.withState(on, statename.Bloom, uint8(0)) != sb.catalyst {
		t.Fatal("bloom off is not the default catalyst")
	}
}
