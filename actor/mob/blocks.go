package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/entity/physics"
	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/server/registry"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
)

// Blocks is what the entity library knows about every block state, built once from the
// registry. The library never reads block names itself; Helix answers with these facts.
// Runs: read from any goroutine once built.
type Blocks struct {
	_ struct{} `image:"-"` // the same for good: never part of a world's image (debug/playback)

	reg   *registry.Blocks
	path  []path.BlockInfo
	phys  []physics.Block
	goals []behavior.Block
	// perch is the log groups random_fly and parrots perch on (with the leaves property).
	perch map[string]bool
	// rules is each state's path-through check.
	rules []pathRule
	// full is set for states whose collision is one whole block.
	full []bool
	// wall is what a cell of a border column reads as: the barrier, a solid block of one
	// whole box. BDS walls the column off for actors without IgnoresBorderCollisions.
	wall uint32
	// topSupport matches BDS(block, up, Any) as the engine answers it
	// (SetTopSupport); nil falls back to blocking motion.
	topSupport func(id uint32) bool
}

// SetTopSupport gives the engine's answer to whether a block holds things on its top face
// (BDS's canProvideSupport, face up, support type Any), which a teleport stands on. Set it
// before any mob ticks; it is read from any region.
func (b *Blocks) SetTopSupport(fn func(id uint32) bool) { b.topSupport = fn }

// TopSupport reports that the block holds things on its top face.
func (b *Blocks) TopSupport(id uint32) bool {
	if b.topSupport != nil {
		return b.topSupport(id)
	}
	return b.Goal(id).BlocksMotion
}

// The BDS material types the tables test (MaterialType numbers, as the registry keeps them).
const (
	materialAir   = registry.MaterialAir
	materialWater = registry.MaterialWater
	materialLava  = registry.MaterialLava
	// materialBubbleColumn is the bubble column's material: air to breathing.
	materialBubbleColumn = registry.MaterialBubbleColumn
	materialPortal       = registry.MaterialPortal
)

// NewBlocks builds the tables for every state in reg from BDS 1.26.60's own block facts, as the
// registry carries them from helix-data: the BlockProperty bits of the block type (BlockType;
// the pathfinder's Props are the same bits), the Material's flag byte (never buildable,
// liquid, blocks motion, solid) and the Block solid flag. Only Kind, the blocks
// BDS tells apart by type, still comes from the name.
func NewBlocks(reg *registry.Blocks) *Blocks {
	n := reg.Count()
	b := &Blocks{reg: reg, perch: map[string]bool{}, path: make([]path.BlockInfo, n), phys: make([]physics.Block, n), goals: make([]behavior.Block, n), full: make([]bool, n)}
	for _, name := range behavior.DefaultWalkBlocks().Perch {
		b.perch[name] = true
	}
	// A missing table leaves every block on BDS's default check.
	rules, _ := data.BlockPathRules()
	b.rules = make([]pathRule, n)
	for id := range n {
		b.fill(uint32(id))                               //nolint:gosec // n is a state count
		if kind, ok := rules[reg.Name(uint32(id))]; ok { //nolint:gosec // n is a state count
			b.rules[id] = readPathRule(kind, reg.Name(uint32(id)), reg.States(uint32(id))) //nolint:gosec // n is a state count
		}
	}
	b.wall, _ = reg.Block(blockname.Barrier)
	return b
}

func (b *Blocks) fill(id uint32) {
	props := b.reg.Properties(id)
	name := b.reg.Name(id)
	states := b.reg.States(id)
	full := fullBox(props.Collision)
	b.full[id] = full
	mat := path.Material(props.Material)
	liquid := props.MaterialFlags&data.MaterialLiquid != 0
	solid := props.MaterialFlags&data.MaterialSolid != 0
	blocksMotion := props.MaterialFlags&data.MaterialBlocksMotion != 0
	top, height := shapeTop(props.Collision)

	info := path.BlockInfo{
		Kind: kindOf(name), Props: path.Props(props.TypeFlags), Material: mat,
		Solid: props.BlockSolid, SolidBlocking: solidBlocking(props.MaterialFlags),
		MaterialSolid: solid,
		Open:          stateTrue(states, statename.OpenBit),
		Extinguished:  stateTrue(states, statename.Extinguished),
		Arms:          armsOf(states),
		Flowing:       name == blockname.FlowingWater,
		VisualTop:     visualTop(name, states, top),
	}
	b.path[id] = info

	b.phys[id] = physics.Block{
		Air: props.Material == materialAir, Material: mat, Friction: props.Friction,
		SoulSand: name == blockname.SoulSand, PowderSnow: name == blockname.PowderSnow,
		Climbable: props.Climbable, StopsDescent: name == blockname.Scaffolding,
		LowJump: name == blockname.HoneyBlock, Restitution: Restitution(name),
		// BDS's stand-on slowdown is slime's and honey's; the inside rules are honey's.
		StandSlow: name == blockname.Slime || name == blockname.HoneyBlock, Honey: name == blockname.HoneyBlock,
		BubbleColumn: name == blockname.BubbleColumn, DragDown: name == blockname.BubbleColumn && stateTrue(states, statename.DragDown),
	}

	b.goals[id] = behavior.Block{
		Name: name, Data: id, Material: mat,
		Ground: groundOf(props),
		Solid:  solid, Liquid: liquid,
		HasCollision: len(props.Collision) > 0, BlocksMotion: blocksMotion,
		Tree:        props.TypeFlags&data.BlockPropertyLeaves != 0 || b.perch[name],
		NoJumpStart: props.TypeFlags&data.BlockPropertyPreventsJumping != 0, NoJumpLanding: props.TypeFlags&propCausesDamage != 0,
		BlockSolid: props.BlockSolid,
		ShapeTop:   top, ShapeHeight: height,
		Stairs: info.Props&path.PropStairs != 0, Slab: info.Props&path.PropSlab != 0, Trapdoor: info.Props&path.PropTrapdoor != 0,
		Fence: info.Props&path.PropFence != 0 && !blockfamily.Wall.Has(name),
	}
	if host, ok := infestedHosts[name]; ok {
		b.goals[id].Host = host
	}
	if inf, ok := hostInfested[name]; ok {
		b.goals[id].Infested = inf
	}
}

// propCausesDamage is BDS's BlockProperty CausesDamage (1<<22), which keeps jump_around_target
// from landing in the block.
const propCausesDamage = 1 << 22

// solidBlocking matches BDS: the material blocks motion and is not never
// buildable, the same bits as the ground test below.
func solidBlocking(flags uint8) bool {
	return flags&(data.MaterialNeverBuildable|data.MaterialBlocksMotion) == data.MaterialBlocksMotion
}

// groundOf is BDS's ground test of the random position search and strolling: the material
// blocks motion and is not never-buildable, and the block type is cube shaped. Glass,
// leaves, slabs, fences and walls are not ground.
func groundOf(p registry.Properties) bool {
	return solidBlocking(p.MaterialFlags) &&
		p.TypeFlags&data.BlockPropertyCubeShaped != 0
}

// Path returns the pathfinder's facts for a state.
func (b *Blocks) Path(id uint32) *path.BlockInfo {
	if int(id) >= len(b.path) {
		return &b.path[0]
	}
	return &b.path[id]
}

// Physics returns physics' facts for a state.
func (b *Blocks) Physics(id uint32) physics.Block {
	if int(id) >= len(b.phys) {
		return physics.Block{Air: true}
	}
	return b.phys[id]
}

// Goal returns the goals' facts for a state.
func (b *Blocks) Goal(id uint32) behavior.Block {
	if int(id) >= len(b.goals) {
		return behavior.Block{}
	}
	return b.goals[id]
}

// Full reports a state whose collision is one whole block.
func (b *Blocks) Full(id uint32) bool { return int(id) < len(b.full) && b.full[id] }

func fullBox(boxes []registry.Box) bool {
	return len(boxes) == 1 && boxes[0] == registry.Box{0, 0, 0, 1, 1, 1}
}

func shapeTop(boxes []registry.Box) (top, height float32) {
	if len(boxes) == 0 {
		return 0, 0
	}
	lo := float32(1)
	for _, bx := range boxes {
		top = max(top, bx[4])
		lo = min(lo, bx[1])
	}
	return top, top - lo
}

func stateTrue(s map[string]any, key string) bool {
	switch v := s[key].(type) {
	case uint8:
		return v != 0
	case int32:
		return v != 0
	}
	return false
}

// armsOf reads a fence, pane or bar's arms from its connection states, which since 1.26
// are part of the block state.
func armsOf(s map[string]any) uint8 {
	var arms uint8
	for i, state := range armStates {
		if stateTrue(s, state) {
			arms |= 1 << i
		}
	}
	return arms
}

// armStates are the connection states in the order of the pathfinder's Arm bits.
var armStates = [...]string{
	statename.ConnectionNorth, statename.ConnectionEast,
	statename.ConnectionSouth, statename.ConnectionWest,
}

// visualTop is how high the block looks inside its cell: water by its depth, otherwise the
// top of its collision, or a whole block.
func visualTop(name string, s map[string]any, top float32) float32 {
	if name == blockname.Water || name == blockname.FlowingWater || name == blockname.Lava || name == blockname.FlowingLava {
		depth, _ := s[statename.LiquidDepth].(int32)
		if depth >= 8 {
			depth = 0
		}
		return 1 - float32(depth+1)/9
	}
	if top > 0 {
		return top
	}
	return 1
}

// Restitution is how bouncy the block called name (without its namespace) is: see
// shape.Restitution.
func Restitution(name string) float32 { return shape.Restitution(name) }

// kindOf is the pathfinder's special blocks.
func kindOf(name string) path.Kind {
	switch name {
	case blockname.Air:
		return path.KindAir
	case blockname.Magma:
		return path.KindMagma
	case blockname.Campfire, blockname.SoulCampfire:
		return path.KindCampfire
	case blockname.HoneyBlock:
		return path.KindHoney
	case blockname.IronDoor:
		return path.KindIronDoor
	case blockname.PowderSnow:
		return path.KindPowderSnow
	case blockname.Scaffolding:
		return path.KindScaffolding
	case blockname.Water, blockname.FlowingWater:
		return path.KindWater
	case blockname.Chest, blockname.TrappedChest:
		return path.KindChest
	}
	if blockfamily.Shelf.Has(name) {
		return path.KindShelf
	}
	return path.KindOther
}

// Silverfish blocks: the block an infested block hides and the reverse.
var (
	infestedHosts = map[string]string{
		blockname.InfestedStone: blockname.Stone, blockname.InfestedCobblestone: blockname.Cobblestone, blockname.InfestedStoneBricks: blockname.StoneBricks,
		blockname.InfestedMossyStoneBricks: blockname.MossyStoneBricks, blockname.InfestedCrackedStoneBricks: blockname.CrackedStoneBricks,
		blockname.InfestedChiseledStoneBricks: blockname.ChiseledStoneBricks, blockname.InfestedDeepslate: blockname.Deepslate,
	}
	hostInfested = func() map[string]string {
		m := make(map[string]string, len(infestedHosts))
		for k, v := range infestedHosts {
			m[v] = k
		}
		return m
	}()
)
