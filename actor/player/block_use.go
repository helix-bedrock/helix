package player

import (
	"strconv"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/block/blockuse"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/block/sign"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// What the first click of a held use did, as BDS keeps it for the repeats: nothing yet, the
// clicked block's own use, or a snapping block item placed (snapsWhenHeld).
const (
	useNothing = iota
	useBlock
	usePlaced
)

// BlockUse is a player clicking a block.
type BlockUse struct {
	Player *Player
	// Pos and Block are the block clicked, Face its side, ClickPos where on it
	// (0 to 1 on each axis).
	Pos      cube.Pos
	Block    uint32
	Face     int32
	ClickPos mgl32.Vec3
	// Item is what the player holds.
	Item ItemStack
}

// BlockUseEvent fires before a player's click on a block does anything. Cancel
// stops both the block's use and the held item's.
type BlockUseEvent struct {
	Cancellable
	Player *Player
	Pos    cube.Pos
	Block  uint32
}

// UseBlockFunc does what clicking the block does. False if the block did not
// take the click, so the held item is used instead.
type UseBlockFunc func(u *BlockUse) bool

// Usable is a block type's own answer to being clicked (BDS's use). False if it
// did not take the click.
type Usable interface {
	Use(u *BlockUse) bool
}

// blockUse is what a click on one vanilla block type does. False if it did not take the click.
type blockUse func(p *Player, r *world.Region, u *BlockUse) bool

// vanillaBlockUses are the uses of the blocks that have one to themselves, by name. The
// families of blocks (chests, signs, candles...) are asked for in vanillaUseBlock.
func vanillaBlockUses() map[string]blockUse {
	return map[string]blockUse{
		blockuse.Bed: (*Player).useBed, blockuse.StrawBed: (*Player).useBed,
		blockname.Jukebox:  (*Player).useJukebox,
		blockname.Campfire: (*Player).useCampfire, blockname.SoulCampfire: (*Player).useCampfire,
		blockname.Frame: (*Player).useFrame, blockname.GlowFrame: (*Player).useFrame,
		blockname.CraftingTable:     (*Player).useCraftingTable,
		blockname.SmithingTable:     (*Player).useSmithingTable,
		blockname.EnchantingTable:   (*Player).useEnchantingTable,
		blockname.Grindstone:        (*Player).useGrindstone,
		blockname.Loom:              (*Player).useLoom,
		blockname.StonecutterBlock:  (*Player).useStonecutter,
		blockname.CartographyTable:  (*Player).useCartography,
		blockname.ChiseledBookshelf: (*Player).useBookshelf,
		blockname.Lectern:           (*Player).useLectern,
		blockname.StructureBlock:    (*Player).useStructureBlock,
		blockname.CommandBlock:      (*Player).useCommandBlock, blockname.RepeatingCommandBlock: (*Player).useCommandBlock,
		blockname.ChainCommandBlock: (*Player).useCommandBlock,
		blockname.Beacon:            (*Player).useBeacon,
		blockname.Cauldron:          (*Player).useCauldron,
		blockname.Beehive:           (*Player).useBeehive, blockname.BeeNest: (*Player).useBeehive,
		nameTurtleEgg:   (*Player).useTurtleEgg,
		blockname.Cake:  (*Player).useCake,
		blockname.Anvil: (*Player).useAnvil, blockname.ChippedAnvil: (*Player).useAnvil,
		blockname.DamagedAnvil: (*Player).useAnvil, blockname.DeprecatedAnvil: (*Player).useAnvil,
		blockname.FlowerPot:    (*Player).useFlowerPot,
		blockname.DecoratedPot: (*Player).useDecoratedPot,
		blockname.Vault:        (*Player).useVault,
		blockname.RedstoneOre:  (*Player).useRedstoneOre, blockname.DeepslateRedstoneOre: (*Player).useRedstoneOre,
	}
}

// useRedstoneOre is a click on a redstone ore: it lights up and leaves the click to the held item.
func (p *Player) useRedstoneOre(r *world.Region, u *BlockUse) bool {
	p.s.ores.Light(r, u.Pos)
	return false
}

// standOnOre lights the redstone ore an entity with its feet at feet stands on, unless it sneaks.
func (s *Host) standOnOre(r *world.Region, feet mgl32.Vec3, sneaking bool) {
	if !sneaking {
		s.ores.Light(r, shape.StandingOn(feet))
	}
}

// restOnOre lights the redstone ore a thing at pos with its underside at bottom lies on. Measured
// on BDS 1.26.70: boats, minecarts, primed TNT and falling blocks light it as mobs do; dropped
// items, experience orbs and end crystals do not.
func (s *Host) restOnOre(r *world.Region, pos mgl32.Vec3, bottom float32) {
	s.standOnOre(r, mgl32.Vec3{pos[0], bottom, pos[2]}, false)
}

// vanillaUseBlock is the clicked block's behaviour, else what the blockuse
// package gives it. Without the doors and switches ability a vanilla block still
// takes the click but does nothing, as in BDS.
func vanillaUseBlock(u *BlockUse) bool {
	p := u.Player
	r := p.entity.Region()
	if r == nil {
		return false
	}
	blocks := p.s.reg.Blocks
	name := blocks.Name(u.Block)
	if p.useGolemStatue(r, u) || p.useOnCopper(r, u) || p.useCompassOnLodestone(r, u) {
		return true
	}
	if b, ok := p.s.game.blocks.Get()[name].(Usable); ok {
		return b.Use(u)
	}
	if p.tillWithHoe(r, u) || p.stripWithAxe(r, u) || p.pickBerries(r, u) || p.pickGlowBerries(r, u) || p.shearPlantTip(r, u) || p.useComposter(r, u) || p.tieToFence(r, u) {
		return true
	}
	if lightLevel(name) >= 0 && lightLevel(u.Item.Name) >= 0 {
		return p.useLightBlock(r, u)
	}
	if p.s.chests.kind[u.Block] != chestNone {
		return p.useChest(r, u)
	}
	if use, ok := p.s.game.blockUses[name]; ok {
		return use(p, r, u)
	}
	if sign.IsBlock(name) {
		return p.useSign(r, u)
	}
	if blockfamily.CandleCake.Has(name) {
		return p.useCandleCake(r, u)
	}
	if blockfamily.Candle.Has(name) {
		return p.useCandle(r, u)
	}
	if blockfamily.Shelf.Has(name) {
		return p.useShelf(r, u)
	}
	if !p.abilities.Flag(AbilityDoorsAndSwitches) {
		return blockuse.Usable(blocks, u.Block)
	}
	if ring := p.s.circuits.RingBell; ring != nil && name == blockname.Bell {
		return ring(r, u.Pos, u.Block, p.entity.Rotation().Yaw)
	}
	if use := p.s.circuits.Use; use != nil && use(r, u.Pos, u.Block) {
		return true
	}
	return blockuse.Use(blocks, r, u.Pos, u.Block, p.entity.Rotation().Yaw)
}

// lightBlockPrefix starts the names of the sixteen light blocks, light_block_0 to 15.
const lightBlockPrefix = "minecraft:light_block_"

// lightLevel is the level in a light block's name, -1 if name is no light block.
func lightLevel(name string) int {
	n, ok := strings.CutPrefix(name, lightBlockPrefix)
	if !ok {
		return -1
	}
	level, err := strconv.Atoi(n)
	if err != nil || level < 0 || level > 15 {
		return -1
	}
	return level
}

// useLightBlock is BDS 1.26.60's light block click: a light block held on a
// light block always takes the click, so nothing is placed, and in creative the block
// becomes the next level, 15 going round to 0 (the chain its registration builds).
func (p *Player) useLightBlock(r *world.Region, u *BlockUse) bool {
	if !p.creative() {
		return true
	}
	next := lightBlockPrefix + strconv.Itoa((lightLevel(p.s.reg.Blocks.Name(u.Block))+1)%16)
	if id, ok := p.s.reg.Blocks.Block(next); ok && r.SetBlock(u.Pos, 0, id) {
		r.UpdateNeighbours(u.Pos)
	}
	return true
}
