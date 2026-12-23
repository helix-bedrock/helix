package farm

import (
	"github.com/helix-bedrock/helix-data/blockname"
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

// nyliumTick is nylium's random tick: it dies when covered.
func (t *Ticker) nyliumTick(r *world.Region, pos cube.Pos) {
	above, ok := r.Block(pos.Side(cube.FaceUp), 0)
	if !ok {
		return
	}
	p, states := t.blocks.Properties(above), t.blocks.States(above)
	covers := p.BlockSolid && p.Translucency < nyliumTranslucency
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