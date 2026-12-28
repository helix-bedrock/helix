// Package copper ages copper blocks: every copper block has four oxidation stages and a
// waxed twin of each, found by their names.
//
// The oxidation roll is BDS's (read in 1.21.3): a random tick draws two numbers; the first
// must be under 0.06826667. Unwaxed copper within four blocks (taxicab, not the block itself)
// that is less oxidized stops it; the rest counts as the same stage or more oxidized. The
// second number must be under the block's [Info.Chance].
//
// API: advanced (block behaviour follows Minecraft versions).
package copper

import (
	"math/rand/v2"
	"strings"

	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// The parts of a copper block's name, after the namespace.
const (
	waxedPart = "waxed_"
	// exposedPart, weatheredPart and oxidizedPart are the starts of the aged stages' names.
	exposedPart   = "exposed_"
	weatheredPart = "weathered_"
	oxidizedPart  = "oxidized_"
	blockName     = "copper_block" // the fresh full block; its other stages are "copper"
	blockOther    = "copper"
	// LastStage is fully oxidized.
	LastStage = 3
)

// stages are the name prefixes of stages 1 to 3.
var stages = [...]string{exposedPart, weatheredPart, oxidizedPart}

// The oxidation roll.
const (
	tickChance  = 0.06826667
	scanReach   = 4
	freshFactor = 0.75
)

// Info is what kind of copper a block is.
type Info struct {
	// Family is the block's name without its stage and wax.
	Family string
	Stage  int8
	Waxed  bool
}

// Chance is how likely a roll that got through takes the block one stage on, with same copper
// blocks near it at its stage and more further on: the share of older ones, itself among them,
// squared, and three quarters of that for copper that has not aged at all.
func (i Info) Chance(same, more int) float32 {
	share := float32(more+1) / float32(more+same+1)
	if i.Stage == 0 {
		return share * share * freshFactor
	}
	return share * share
}

// Table knows every block state's copper kind. It does not change once built.
type Table struct {
	_ struct{} `image:"-"` // the same for good: never part of a world's image (debug/playback)

	blocks *registry.Blocks
	info   []Info
	is     []bool
}

// NewTable finds the copper blocks.
func NewTable(blocks *registry.Blocks) *Table {
	n := blocks.Count()
	t := &Table{blocks: blocks, info: make([]Info, n), is: make([]bool, n)}
	byName := map[string]Info{}
	known := map[string]bool{}
	for id := range uint32(n) { //nolint:gosec // block counts fit
		name := blocks.Name(id)
		in, seen := byName[name]
		if !seen {
			in, known[name] = t.parse(name)
			byName[name] = in
		}
		t.info[id], t.is[id] = in, known[name]
	}
	return t
}

// parse splits a block's name; ok is false for a block that is no ageing copper.
func (t *Table) parse(name string) (Info, bool) {
	base, ok := strings.CutPrefix(name, identifier.Prefix)
	if !ok {
		return Info{}, false
	}
	var in Info
	base, in.Waxed = strings.CutPrefix(base, waxedPart)
	for i, p := range stages {
		if rest, found := strings.CutPrefix(base, p); found {
			base, in.Stage = rest, int8(i+1) //nolint:gosec // 1 to 3
			break
		}
	}
	if base == blockName {
		base = blockOther
	}
	in.Family = base
	if _, ok := t.blocks.Block(identifier.Prefix + stages[LastStage-1] + base); !ok {
		return Info{}, false
	}
	// The name must be the one this kind really has: "minecraft:copper" is no block.
	return in, t.Name(in) == name
}

// Name is the name of the block of that kind.
func (t *Table) Name(in Info) string {
	base := in.Family
	switch {
	case in.Stage > 0:
		base = stages[in.Stage-1] + base
	case base == blockOther && !in.Waxed:
		base = blockName
	}
	if in.Waxed {
		base = waxedPart + base
	}
	return identifier.Prefix + base
}

// Of is the copper kind of a block state.
func (t *Table) Of(block uint32) (Info, bool) {
	if t == nil || int(block) >= len(t.is) || !t.is[block] {
		return Info{}, false
	}
	return t.info[block], true
}

// As is the state of the block as another kind of the same family, keeping its states.
func (t *Table) As(block uint32, in Info) (uint32, bool) {
	return t.blocks.StateID(t.Name(in), t.blocks.States(block))
}

// Ticker adds copper's ageing to another BlockTicker.
type Ticker struct {
	world.BlockTicker
	t      *Table
	change func(r *world.Region, pos cube.Pos, block uint32, to Info) bool
}

// NewTicker returns a Ticker that hands everything else to next. change turns the block at
// pos into its kind to.
func NewTicker(t *Table, change func(r *world.Region, pos cube.Pos, block uint32, to Info) bool, next world.BlockTicker) *Ticker {
	return &Ticker{BlockTicker: next, t: t, change: change}
}

func (k *Ticker) ages(block uint32) bool {
	in, ok := k.t.Of(block)
	return ok && !in.Waxed && in.Stage < LastStage
}

// RandomTicks takes unwaxed copper that can still oxidize, and the next ticker's blocks.
func (k *Ticker) RandomTicks(block uint32, layer uint8) bool {
	return layer == 0 && k.ages(block) || k.BlockTicker.RandomTicks(block, layer)
}

// RandomTick rolls a copper block's oxidation, and hands other blocks on.
func (k *Ticker) RandomTick(r *world.Region, pos cube.Pos, block uint32, layer uint8) {
	if layer != 0 || !k.ages(block) {
		k.BlockTicker.RandomTick(r, pos, block, layer)
		return
	}
	first, second := rand.Float32(), rand.Float32() //nolint:gosec // game randomness
	if first >= tickChance {
		return
	}
	in, _ := k.t.Of(block)
	same, more := 0, 0
	for dx := -scanReach; dx <= scanReach; dx++ {
		for dy := -scanReach; dy <= scanReach; dy++ {
			for dz := -scanReach; dz <= scanReach; dz++ {
				d := abs(dx) + abs(dy) + abs(dz)
				if d == 0 || d > scanReach {
					continue
				}
				b, ok := r.Block(cube.Pos{pos[0] + dx, pos[1] + dy, pos[2] + dz}, 0)
				if !ok {
					continue
				}
				o, ok := k.t.Of(b)
				if !ok || o.Waxed {
					continue
				}
				switch {
				case o.Stage < in.Stage:
					return
				case o.Stage > in.Stage:
					more++
				default:
					same++
				}
			}
		}
	}
	if second < in.Chance(same, more) {
		in.Stage++
		k.change(r, pos, block, in)
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// Next is the ticker this one hands every call it does not take to.
func (k *Ticker) Next() world.BlockTicker { return k.BlockTicker }

// PassesNeighbour reports true: this ticker has no NeighbourChanged of its own.
func (*Ticker) PassesNeighbour(uint32, uint8) bool { return true }

// PassesPlaced reports true: this ticker has no Placed of its own.
func (*Ticker) PassesPlaced(uint32, uint8) bool { return true }

// PassesQueued implements world.ChainLink: copper has no queued tick.
func (*Ticker) PassesQueued(uint32) bool { return true }
