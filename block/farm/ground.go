package farm

import (
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// Mycelium and nylium on their random ticks, matching BDS 1.26.70 (read in the code and measured
// under every block on a server):
//
//   - Mycelium under a solid block that is no huge mushroom, with light under 4 above it, turns to
//     dirt. Otherwise, with light 9 or more above it, it tries 4 times to spread to a dirt block
//     within 1 on x and z and 2 on y that has light 4 or more above it and no block of a solid
//     material (a fence or leaves count) and no liquid there.
//   - Nylium turns to netherrack under a solid block that lets through less than a fifth of the light
//     (not wool, glowstone or slime), a stair the right way up or a bottom slab. It spreads only with
//     bone meal.
const (
	// myceliumStays is the light above it mycelium lives in under anything.
	myceliumStays = 4
	// myceliumSpreads is the light above it mycelium spreads in, and myceliumTries how often it
	// tries in one random tick.
	myceliumSpreads = 9
	myceliumTries   = 4
	// myceliumReach and myceliumReachY are how far it spreads.
	myceliumReach  = 1
	myceliumReachY = 2
	// nyliumTranslucency is the share of the light a block over nylium must let through for it to live.
	nyliumTranslucency = 0.2
)

// myceliumKit holds the blocks mycelium and nylium need.
type myceliumKit struct{ mycelium, netherrack uint32 }

// newMyceliumKit finds mycelium and the nyliums and gives them their kinds.
func (t *Ticker) newMyceliumKit() *myceliumKit {
	b := t.blocks
	k := &myceliumKit{mycelium: blockOrNone(b, blockname.Mycelium), netherrack: blockOrNone(b, blockname.Netherrack)}
	for name, kind := range map[string]kind{blockname.Mycelium: kindMycelium, blockname.CrimsonNylium: kindNylium, blockname.WarpedNylium: kindNylium} {
		if id, ok := b.Block(name); ok {
			t.info[id].kind = kind
		}
	}
	return k
}

// myceliumTick is mycelium's random tick: it dies when covered, else spreads.
func (t *Ticker) myceliumTick(r *world.Region, pos cube.Pos) {
	up := pos.Side(cube.FaceUp)
	above, ok := r.Block(up, 0)
	if !ok {
		return
	}
	light := r.Brightness(up, t.skyDarken())
	if light < myceliumStays && t.blocks.Properties(above).BlockSolid {
		if _, mushroom := t.blocks.States(above)[statename.HugeMushroomBits]; !mushroom {
			t.change(r, Fade, pos, pos, t.dirt)
			return
		}
	}
	if light < myceliumSpreads {
		return
	}
	rng := t.rng(r)
	for range myceliumTries {
		dz := rng.IntN(2*myceliumReach+1) - myceliumReach
		dy := rng.IntN(2*myceliumReachY+1) - myceliumReachY
		dx := rng.IntN(2*myceliumReach+1) - myceliumReach
		at := pos.Add(cube.Pos{dx, dy, dz})
		if b, ok := r.Block(at, 0); ok && b == t.dirt && t.myceliumTakes(r, at.Side(cube.FaceUp)) {
			t.change(r, Spread, pos, at, t.myceliumKit.mycelium)
		}
	}
}

// myceliumTakes reports whether what is at up lets mycelium spread to the dirt under it.
func (t *Ticker) myceliumTakes(r *world.Region, up cube.Pos) bool {
	above, ok := r.Block(up, 0)
	if !ok || r.Brightness(up, t.skyDarken()) < myceliumStays {
		return false
	}
	p := t.blocks.Properties(above)
	return !p.SolidMaterial && p.Material != registry.MaterialWater && p.Material != registry.MaterialLava
}

// nyliumTick is nylium's random tick: it dies under a block that is solid, or solid seen from above
// (a dirt path), and lets no light through. Measured on BDS 1.26.70 under 80 blocks.
func (t *Ticker) nyliumTick(r *world.Region, pos cube.Pos) {
	above, ok := r.Block(pos.Side(cube.FaceUp), 0)
	if !ok {
		return
	}
	p, states := t.blocks.Properties(above), t.blocks.States(above)
	covers := (p.BlockSolid || p.TypeFlags&data.BlockPropertySolidTop != 0) && p.Translucency < nyliumTranslucency
	if upside, ok := states[statename.UpsideDownBit].(uint8); ok && p.Stairs {
		covers = covers || upside == 0
	}
	if half, ok := states[statename.VerticalHalf].(string); ok && p.HalfSlab {
		covers = covers || half == statename.ValueBottom
	}
	if covers {
		t.change(r, Fade, pos, pos, t.myceliumKit.netherrack)
	}
}

// Budding amethyst growing its buds, matching BDS 1.26.70 (read in the code, the rates measured): in
// 1 of 5 random ticks it takes one of its six sides. Air or water there becomes a small bud, and a
// bud that grows from this side its next stage, up to the cluster.

// amethystOdds is the 1 in N roll of a random tick that grows a bud.
const amethystOdds = 5

// amethystStages are a bud's stages, from the first to the last.
var amethystStages = [...]string{blockname.SmallAmethystBud, blockname.MediumAmethystBud, blockname.LargeAmethystBud, blockname.AmethystCluster}

// amethystKit holds the buds by stage and by the face of the budding amethyst they grow from.
type amethystKit struct {
	buds [len(amethystStages)][cube.FaceEast + 1]uint32
}

// newAmethystKit finds the buds and gives budding amethyst its kind. A bud missing from the game data
// leaves budding amethyst without one: nothing grows.
func (t *Ticker) newAmethystKit() *amethystKit {
	b, k := t.blocks, &amethystKit{}
	for stage, name := range amethystStages {
		states, ok := b.Block(name)
		if !ok {
			return k
		}
		turned := map[string]any{}
		for key, v := range b.States(states) {
			turned[key] = v
		}
		for face := range k.buds[stage] {
			if _, named := turned[statename.BlockFace]; named {
				turned[statename.BlockFace] = cube.Face(face).String()
			} else {
				turned[statename.FacingDirection] = int32(face) //nolint:gosec // 0 to 5
			}
			if k.buds[stage][face], ok = b.StateID(name, turned); !ok {
				return k
			}
		}
	}
	if id, ok := b.Block(blockname.BuddingAmethyst); ok {
		t.info[id].kind = kindBuddingAmethyst
	}
	return k
}

// amethystTick is budding amethyst's random tick.
func (t *Ticker) amethystTick(r *world.Region, pos cube.Pos) {
	rng := t.rng(r)
	if rng.IntN(amethystOdds) != 0 {
		return
	}
	face := cube.Face(rng.IntN(int(cube.FaceEast) + 1))
	at := pos.Side(face)
	there, ok := r.Block(at, 0)
	if !ok {
		return
	}
	buds := &t.amethystKit.buds
	if there == t.blocks.Air() || t.blocks.Properties(there).Material == registry.MaterialWater {
		t.change(r, Grow, pos, at, buds[0][face])
		return
	}
	for stage := range len(buds) - 1 {
		if there == buds[stage][face] {
			t.change(r, Grow, pos, at, buds[stage+1][face])
			return
		}
	}
}

// Till is what a hoe makes of a block: the block it becomes, whether the hoe's on_tool_used
// runs (its sound and a point of wear), and an item the block drops.
type Till struct {
	Block uint32
	// ToolUsed is false for rooted dirt, whose use with a hoe does not call it.
	ToolUsed bool
	// Drop is the item dropped, "" for none: rooted dirt drops hanging roots.
	Drop string
}

// tillTable is BDS's dirt blocks with their tilled block (each block's use with an item
// tagged minecraft:is_hoe): dirt, grass and dirt paths become farmland, coarse dirt becomes
// dirt, and rooted dirt becomes dirt and drops hanging roots.
func (t *Ticker) tillTable() map[uint32]Till {
	m := map[uint32]Till{}
	add := func(from, to string, toolUsed bool, drop string) {
		f, ok := t.blocks.Block(from)
		if !ok {
			return
		}
		into, ok := t.blocks.Block(to)
		if !ok {
			return
		}
		m[f] = Till{Block: into, ToolUsed: toolUsed, Drop: drop}
	}
	add(blockname.Dirt, Farmland, true, "")
	add(blockname.GrassBlock, Farmland, true, "")
	add(blockname.GrassPath, Farmland, true, "")
	add(blockname.CoarseDirt, blockname.Dirt, true, "")
	add(blockname.DirtWithRoots, blockname.Dirt, false, HangingRoots)
	return m
}

// Tilled returns what a hoe makes of block, false if it is not tilled. Runs: any goroutine.
func (t *Ticker) Tilled(block uint32) (Till, bool) {
	k, ok := t.tills[t.blocks.Default(block)]
	return k, ok
}

// TillAt tills the block at pos as a hoe used on it does, with no check of what is above: BDS's
// dirt blocks make none. It returns what it did, false if the block is not tilled. The caller
// plays the hoe's sound, wears it and drops Drop. Runs: owner of the region.
func (t *Ticker) TillAt(r *world.Region, pos cube.Pos) (Till, bool) {
	b, ok := r.Block(pos, 0)
	if !ok {
		return Till{}, false
	}
	k, ok := t.Tilled(b)
	if !ok {
		return Till{}, false
	}
	t.set(r, pos, k.Block)
	return k, true
}
