package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/fire"
	"github.com/helix-bedrock/helix/game/portal"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
)

// chargeScene is a stone floor with a player over it who holds five fire charges.
func chargeScene(t *testing.T, register func(*Setup)) (*Player, *world.Dimension) {
	t.Helper()
	p, d := apiWorldOf(t, register, true)
	p.s.setUpMobs()
	p.flush, p.reachScale = func() {}, 1
	support, err := attach.New(p.s.reg.Blocks)
	if err != nil {
		t.Fatal(err)
	}
	p.s.fire = fire.NewTicker(p.s.reg, support, fire.Rules{}, nil, nil)
	blocks, err := portal.NewBlocks(p.s.reg.Blocks)
	if err != nil {
		t.Fatal(err)
	}
	records, err := portal.LoadRecords(nil, func([]byte) {})
	if err != nil {
		t.Fatal(err)
	}
	p.s.portals = &portal.Portals{Blocks: blocks, Records: records}
	p.s.ruleSet.Load().TNTExplodes = true
	onRegion(d, func(r *world.Region) {
		for x := range 16 {
			for z := range 16 {
				setNamed(t, p, r, cube.Pos{x, chargeFloor, z}, blockname.Stone, nil)
			}
		}
	})
	return p, d
}

// chargeFloor is the height of a chargeScene's floor.
const chargeFloor = -2

// chargeBlock is a block of a scene and its states.
type chargeBlock struct {
	at     cube.Pos
	name   string
	states map[string]any
}

// chargeClick is one click with fire charges and what BDS 1.26.70 was measured to do.
type chargeClick struct {
	name   string
	blocks []chargeBlock
	click  cube.Pos
	face   cube.Face
	mode   int32
	// want is the block at at afterwards, with state set to value if state is given.
	at    cube.Pos
	want  string
	state string
	value uint8
	left  int32
}

// chargeSpot is the block a click's scene is built around, on the floor beside the player.
func chargeSpot(p *Player) cube.Pos {
	at := world.BlockAt(p.entity.Position())
	return cube.Pos{at[0] + 2, chargeFloor + 1, at[2]}
}

// run makes the click and checks it.
func (c chargeClick) run(t *testing.T, p *Player, d *world.Dimension) {
	t.Helper()
	onRegion(d, func(r *world.Region) {
		for _, b := range c.blocks {
			setNamed(t, p, r, b.at, b.name, b.states)
		}
	})
	runIn(t, d, func(r *world.Region) {
		p.gameMode, p.placeCredits = c.mode, placeCreditMax
		p.inventory.main[p.inventory.held] = ItemStack{Name: itemname.FireCharge, Count: 5}
		used := p.useItemOn(c.click, int32(c.face), mgl32.Vec3{0.5, 0.5, 0.5}, true)
		if lit := c.left != 5 || c.mode == GameModeCreative; used != lit {
			t.Errorf("used %v, want %v", used, lit)
		}
		b, _ := r.Block(c.at, 0)
		if got := p.s.reg.Blocks.Name(b); got != c.want {
			t.Errorf("%s at %v, want %s", got, c.at, c.want)
		}
		if c.state != "" {
			if v, _ := p.s.reg.Blocks.States(b)[c.state].(uint8); v != c.value {
				t.Errorf("%s is %d, want %d", c.state, v, c.value)
			}
		}
		if n := p.inventory.Held().Count; int32(n) != c.left {
			t.Errorf("%d charges left, want %d", n, c.left)
		}
	})
}

// TestFireChargeSetsFire clicks blocks with a fire charge: fire where fire can stand, else
// nothing and the charge kept.
func TestFireChargeSetsFire(t *testing.T) {
	t.Parallel()
	p, _ := chargeScene(t, func(*Setup) {})
	at := chargeSpot(p)
	floor, up := at.Side(cube.FaceDown), at.Side(cube.FaceUp)
	for _, c := range []chargeClick{
		{name: "stone", click: floor, face: cube.FaceUp, at: at, want: blockname.Fire, left: 4},
		// The fire turns to soul fire by itself, which is block/fire's.
		{name: "soul sand", blocks: []chargeBlock{{at: floor, name: blockname.SoulSand}}, click: floor, face: cube.FaceUp, at: at, want: blockname.Fire, left: 4},
		{name: "creative", click: floor, face: cube.FaceUp, mode: GameModeCreative, at: at, want: blockname.Fire, left: 5},
		{name: "adventure", click: floor, face: cube.FaceUp, mode: GameModeAdventure, at: at, want: blockname.Air, left: 5},
		{name: "side taken", blocks: []chargeBlock{{at: at, name: blockname.Stone}, {at: up, name: blockname.Glass}}, click: at, face: cube.FaceUp, at: up, want: blockname.Glass, left: 5},
		{name: "nothing below", blocks: []chargeBlock{{at: up, name: blockname.Netherrack}}, click: up, face: cube.FaceWest, at: up.Side(cube.FaceWest), want: blockname.Air, left: 5},
		{name: "planks", blocks: []chargeBlock{{at: up, name: blockname.OakPlanks}}, click: up, face: cube.FaceWest, at: up.Side(cube.FaceWest), want: blockname.Fire, left: 4},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, d := chargeScene(t, func(*Setup) {})
			c.run(t, p, d)
		})
	}
}

// TestFireChargeLightsPortal fills an obsidian frame.
func TestFireChargeLightsPortal(t *testing.T) {
	t.Parallel()
	p, d := chargeScene(t, func(*Setup) {})
	at := chargeSpot(p)
	var frame []chargeBlock
	for z := -1; z <= 2; z++ {
		for y := -1; y <= 3; y++ {
			if z == -1 || z == 2 || y == -1 || y == 3 {
				frame = append(frame, chargeBlock{at: at.Add(cube.Pos{0, y, z}), name: blockname.Obsidian})
			}
		}
	}
	chargeClick{blocks: frame, click: at.Side(cube.FaceDown), face: cube.FaceUp, at: at.Add(cube.Pos{0, 2, 1}), want: blockname.Portal, left: 4}.run(t, p, d)
}

// TestFireChargeRefused refuses the ignite event: no fire, and the charge is kept.
func TestFireChargeRefused(t *testing.T) {
	t.Parallel()
	var heard []IgniteCause
	p, d := chargeScene(t, func(s *Setup) {
		if err := OnBlockIgnite(s, func(e *BlockIgniteEvent) {
			heard = append(heard, e.Cause)
			e.Cancel()
		}, Normal); err != nil {
			t.Fatal(err)
		}
	})
	at := chargeSpot(p)
	chargeClick{click: at.Side(cube.FaceDown), face: cube.FaceUp, at: at, want: blockname.Air, left: 5}.run(t, p, d)
	if len(heard) != 1 || heard[0] != IgniteFireCharge {
		t.Errorf("heard %v", heard)
	}
}

// TestFireChargeLightsBlocks clicks the blocks a fire charge lights, and the same ones it
// leaves: already lit, or with no air beside the face clicked.
func TestFireChargeLightsBlocks(t *testing.T) {
	t.Parallel()
	p, _ := chargeScene(t, func(*Setup) {})
	at := chargeSpot(p)
	side := at.Side(cube.FaceWest)
	unlit, lit := map[string]any{statename.Lit: uint8(0)}, map[string]any{statename.Lit: uint8(1)}
	out, burns := map[string]any{statename.Extinguished: uint8(1)}, map[string]any{statename.Extinguished: uint8(0)}
	for _, c := range []chargeClick{
		{name: "tnt", blocks: []chargeBlock{{at: at, name: blockname.Tnt}}, want: blockname.Air, left: 4},
		{name: "tnt behind glass", blocks: []chargeBlock{{at: at, name: blockname.Tnt}, {at: side, name: blockname.Glass}}, want: blockname.Air, left: 4},
		{name: "campfire", blocks: []chargeBlock{{at: at, name: blockname.Campfire, states: out}}, want: blockname.Campfire, state: statename.Extinguished, left: 4},
		{name: "soul campfire", blocks: []chargeBlock{{at: at, name: blockname.SoulCampfire, states: out}}, want: blockname.SoulCampfire, state: statename.Extinguished, left: 4},
		{name: "lit campfire", blocks: []chargeBlock{{at: at, name: blockname.Campfire, states: burns}}, want: blockname.Campfire, state: statename.Extinguished, left: 5},
		{name: "campfire behind glass", blocks: []chargeBlock{{at: at, name: blockname.Campfire, states: out}, {at: side, name: blockname.Glass}}, want: blockname.Campfire, state: statename.Extinguished, value: 1, left: 5},
		{name: "candle", blocks: []chargeBlock{{at: at, name: blockname.Candle, states: unlit}}, want: blockname.Candle, state: statename.Lit, value: 1, left: 4},
		{name: "lit candle", blocks: []chargeBlock{{at: at, name: blockname.Candle, states: lit}}, want: blockname.Candle, state: statename.Lit, value: 1, left: 5},
		{name: "candle cake", blocks: []chargeBlock{{at: at, name: blockname.CandleCake, states: unlit}}, want: blockname.CandleCake, state: statename.Lit, value: 1, left: 4},
		{name: "lit candle cake", blocks: []chargeBlock{{at: at, name: blockname.CandleCake, states: lit}}, want: blockname.CandleCake, state: statename.Lit, value: 1, left: 5},
	} {
		c.click, c.face, c.at = at, cube.FaceWest, at
		t.Run(c.name, func(t *testing.T) {
			p, d := chargeScene(t, func(*Setup) {})
			c.run(t, p, d)
		})
	}
}
