package circuit_test

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// partLinks are the parts (circuit.LinkPart) one part's links reach, in and out, each by
// position with the path of its first link.
type partLinks struct {
	// in are the parts feeding the part, by position, with their paths.
	in map[cube.Pos][]cube.Pos
	// out are the parts the part feeds, by position, with their paths.
	out map[cube.Pos][]cube.Pos
}

// linksOf collects the part links of the part at pos.
func (w *testWorld) linksOf(r *world.Region, pos cube.Pos) partLinks {
	l := partLinks{in: map[cube.Pos][]cube.Pos{}, out: map[cube.Pos][]cube.Pos{}}
	add := func(m map[cube.Pos][]cube.Pos) circuit.LinkFn {
		return func(k circuit.Link) {
			if k.Kind != circuit.LinkPart || k.Pos == pos {
				return
			}
			if _, ok := m[k.Pos]; !ok {
				m[k.Pos] = slices.Clone(k.Path)
			}
		}
	}
	w.circuits.Links(r, pos, add(l.in), add(l.out))
	return l
}

// directPart is what one part of a chain must link to: only its direct feeders and the
// parts it feeds directly, each with the path along the dust (nil for none).
type directPart struct {
	// name says which part it is, for messages.
	name string
	// pos is the part's position.
	pos cube.Pos
	// in are the parts feeding it directly, with the dust between, source end first.
	in map[cube.Pos][]cube.Pos
	// out are the parts it feeds directly, with the dust between, source end first.
	out map[cube.Pos][]cube.Pos
}

// checkDirect checks each part's links against what it must link to.
func (w *testWorld) checkDirect(t *testing.T, parts []directPart) {
	t.Helper()
	w.run(func(r *world.Region) {
		for _, p := range parts {
			got := w.linksOf(r, p.pos)
			for _, side := range []struct {
				what      string
				got, want map[cube.Pos][]cube.Pos
			}{{"powered by", got.in, p.in}, {"powers", got.out, p.out}} {
				for pos, path := range side.got {
					want, ok := side.want[pos]
					if !ok {
						t.Errorf("%s is %s %v, not a direct link", p.name, side.what, pos)
						continue
					}
					if !slices.Equal(path, want) {
						t.Errorf("%s %s %v: path %v, want %v", p.name, side.what, pos, path, want)
					}
				}
				for pos := range side.want {
					if _, ok := side.got[pos]; !ok {
						t.Errorf("%s is not %s %v", p.name, side.what, pos)
					}
				}
			}
		}
	})
}

// links is a map of positions to paths, for directPart.
type links = map[cube.Pos][]cube.Pos

// The repeater and comparator's cardinal_direction names the side their input is on: one
// set "west" takes power from the west and gives it to the east.
const inputWest = "west"

// lever → dust → repeater → dispenser: the dispenser lists only the repeater, the repeater
// the lever along the dust.
func TestDirectLinksLeverDustRepeater(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	y := surfaceY
	lever, rep, disp := cube.Pos{0, y, 0}, cube.Pos{3, y, 0}, cube.Pos{4, y, 0}
	dust := []cube.Pos{{1, y, 0}, {2, y, 0}}
	w.run(func(r *world.Region) {
		place(r, disp, w.state(t, "minecraft:dispenser", nil))
		place(r, rep, w.state(t, "minecraft:unpowered_repeater", map[string]any{"minecraft:cardinal_direction": inputWest}))
		for _, p := range dust {
			place(r, p, w.state(t, "minecraft:redstone_wire", nil))
		}
		place(r, lever, w.state(t, "minecraft:lever", map[string]any{"lever_direction": "up_north_south", "open_bit": uint8(1)}))
	})
	w.wait(t, func(r *world.Region) bool { return w.states(r, disp)["triggered_bit"] == uint8(1) })
	w.checkDirect(t, []directPart{
		{"lever", lever, links{}, links{rep: dust}},
		{"repeater", rep, links{lever: dust}, links{disp: nil}},
		{"dispenser", disp, links{rep: nil}, links{}},
	})
}

// lever → comparator → dust → repeater → dispenser (the owner's scene): each part lists
// only the part right before and after it, the dust counting as direct.
func TestDirectLinksComparatorChain(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	y := surfaceY
	lever, comp, rep, disp := cube.Pos{0, y, 0}, cube.Pos{1, y, 0}, cube.Pos{4, y, 0}, cube.Pos{5, y, 0}
	dust := []cube.Pos{{2, y, 0}, {3, y, 0}}
	w.run(func(r *world.Region) {
		place(r, disp, w.state(t, "minecraft:dispenser", nil))
		place(r, rep, w.state(t, "minecraft:unpowered_repeater", map[string]any{"minecraft:cardinal_direction": inputWest}))
		for _, p := range dust {
			place(r, p, w.state(t, "minecraft:redstone_wire", nil))
		}
		place(r, comp, w.state(t, "minecraft:unpowered_comparator", map[string]any{"minecraft:cardinal_direction": inputWest}))
		place(r, lever, w.state(t, "minecraft:lever", map[string]any{"lever_direction": "up_north_south", "open_bit": uint8(1)}))
	})
	w.wait(t, func(r *world.Region) bool { return w.states(r, disp)["triggered_bit"] == uint8(1) })
	w.checkDirect(t, []directPart{
		{"lever", lever, links{}, links{comp: nil}},
		{"comparator", comp, links{lever: nil}, links{rep: dust}},
		{"repeater", rep, links{comp: dust}, links{disp: nil}},
		{"dispenser", disp, links{rep: nil}, links{}},
	})
}

// lever → repeater → lamp: the lamp lists the repeater, not the lever.
func TestDirectLinksLeverRepeaterLamp(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	y := surfaceY
	lever, rep, lamp := cube.Pos{0, y, 0}, cube.Pos{1, y, 0}, cube.Pos{2, y, 0}
	w.run(func(r *world.Region) {
		place(r, lamp, w.state(t, "minecraft:redstone_lamp", nil))
		place(r, rep, w.state(t, "minecraft:unpowered_repeater", map[string]any{"minecraft:cardinal_direction": inputWest}))
		place(r, lever, w.state(t, "minecraft:lever", map[string]any{"lever_direction": "up_north_south", "open_bit": uint8(1)}))
	})
	w.wait(t, func(r *world.Region) bool { return w.name(r, lamp) == "minecraft:lit_redstone_lamp" })
	w.checkDirect(t, []directPart{
		{"lever", lever, links{}, links{rep: nil}},
		{"repeater", rep, links{lever: nil}, links{lamp: nil}},
		{"lamp", lamp, links{rep: nil}, links{}},
	})
}

// lever → comparator → dust around two corners → lamp: the comparator's dust links it to
// the lamp as a lever's does, with the corner path.
func TestDirectLinksComparatorDustLamp(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	y := surfaceY
	lever, comp, lamp := cube.Pos{0, y, 0}, cube.Pos{1, y, 0}, cube.Pos{5, y, 2}
	dust := []cube.Pos{{2, y, 0}, {3, y, 0}, {3, y, 1}, {3, y, 2}, {4, y, 2}}
	w.run(func(r *world.Region) {
		place(r, lamp, w.state(t, "minecraft:redstone_lamp", nil))
		for _, p := range dust {
			place(r, p, w.state(t, "minecraft:redstone_wire", nil))
		}
		place(r, comp, w.state(t, "minecraft:unpowered_comparator", map[string]any{"minecraft:cardinal_direction": inputWest}))
		place(r, lever, w.state(t, "minecraft:lever", map[string]any{"lever_direction": "up_north_south", "open_bit": uint8(1)}))
	})
	w.wait(t, func(r *world.Region) bool { return w.name(r, lamp) == "minecraft:lit_redstone_lamp" })
	w.checkDirect(t, []directPart{
		{"comparator", comp, links{lever: nil}, links{lamp: dust}},
		{"lamp", lamp, links{comp: dust}, links{}},
	})
}

// lever → repeater → stone → lamp beside the stone: the lamp lists the repeater, not the
// stone, with the stone as the path between them.
func TestDirectLinksThroughBlock(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	y := surfaceY
	lever, rep, stone, lamp := cube.Pos{0, y, 0}, cube.Pos{1, y, 0}, cube.Pos{2, y, 0}, cube.Pos{2, y, 1}
	w.run(func(r *world.Region) {
		place(r, lamp, w.state(t, "minecraft:redstone_lamp", nil))
		place(r, stone, w.state(t, "minecraft:stone", nil))
		place(r, rep, w.state(t, "minecraft:unpowered_repeater", map[string]any{"minecraft:cardinal_direction": inputWest}))
		place(r, lever, w.state(t, "minecraft:lever", map[string]any{"lever_direction": "up_north_south", "open_bit": uint8(1)}))
	})
	w.wait(t, func(r *world.Region) bool { return w.name(r, lamp) == "minecraft:lit_redstone_lamp" })
	through := []cube.Pos{stone}
	w.checkDirect(t, []directPart{
		{"repeater", rep, links{lever: nil}, links{lamp: through}},
		{"lamp", lamp, links{rep: through}, links{}},
	})
}

// states are the block states of the block at pos.
func (w *testWorld) states(r *world.Region, pos cube.Pos) map[string]any {
	b, _ := r.Block(pos, 0)
	return w.reg.Blocks.States(b)
}
