package player

import (
	"maps"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// BDS's numbers for items a broken block throws out, and the enchantments its drop
// rules read from the tool.
const (
	dropInset      = 0.15
	dropSpan       = 0.7
	blockDropDelay = 10
	// Every new item's speed, from BDS 1.26.60's ItemActor constructor:
	// sideways r*0.2-0.1 on x and z, up 0.2.
	dropDriftSpan = 0.2
	dropUp        = 0.2
)

// minesEnchanted reports whether held's enchantments count when it breaks a block. Those of an
// enchanted book do not, as in BDS.
func minesEnchanted(held ItemStack) bool {
	return held.Name != itemname.EnchantedBook
}

// minesSilky reports whether what the player holds breaks a block with Silk Touch.
func (p *Player) minesSilky() bool {
	held := p.inventory.main[p.inventory.held]
	return minesEnchanted(held) && held.HasEnchant(item.EnchantSilkTouch)
}

// harvests reports whether the item in b is the right tool, or none is needed. Only
// the tool speed hook works this out, so it runs here.
func (g *gameplay) harvests(b *BreakInfo) bool {
	g.sys.ToolSpeed(b)
	return b.Harvest
}

// BlockDrop is one item a broken block is about to throw out, and how.
type BlockDrop struct {
	Stack ItemStack
	// Pos is where it appears, Velocity how it moves.
	Pos, Velocity mgl32.Vec3
	// PickupDelay is how many ticks pass before it can be picked up.
	PickupDelay int32
}

// NewBlockDrop returns a drop thrown from the block at pos as BDS throws them: a
// random spot inside the block, with its usual delay. w is where it goes, whose generator is used.
func NewBlockDrop(w world.Place, pos cube.Pos, s ItemStack) BlockDrop {
	return BlockDrop{
		Stack: s, Pos: blockVec(pos).Add(mgl32.Vec3{dropOffset(w), dropOffset(w), dropOffset(w)}),
		Velocity: mgl32.Vec3{dropDrift(w), dropUp, dropDrift(w)}, PickupDelay: blockDropDelay,
	}
}

// BlockDropsEvent is a block a player is breaking, with what it is about to drop. The
// block is still there, with its block entity. It fires for every break, so listeners
// can make a block drop where it would not: the wrong tool or creative give an empty
// Drops. Change, add or remove drops as you like; to add one, use NewBlockDrop.
// Cancelling drops nothing, and a stack given to the player with Give need only be
// removed from Drops.
type BlockDropsEvent struct {
	Cancellable
	Player *Player
	Region *world.Region
	Pos    cube.Pos
	// Block is the state being broken.
	Block uint32
	// Item is the held item after this break wore it, empty if that broke it.
	Item ItemStack
	// Harvest says vanilla's rule let the block drop: not creative, and the right
	// tool or none needed.
	Harvest bool
	Drops   []BlockDrop
	// XP is the experience the block gives, as orbs from the block's corner.
	XP int32
}

// OnBlockDrops listens to what blocks broken by players are about to drop.
func OnBlockDrops(s *Setup, fn func(e *BlockDropsEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.dropsEv, fn, p, opts...)
}

// SetBlockDrops replaces what a block drops, by its name; a nil rule drops nothing.
func (s *Setup) SetBlockDrops(block string, rule loot.Rule) error {
	if s.h.frozen {
		return registry.ErrFrozen
	}
	s.h.game.dropRules.Set(s.by(), block, func(m *map[string]loot.Rule) { (*m)[block] = rule })
	return nil
}

// DropsFunc returns the items a block drops and the experience it gives, given what
// broke it. Replace it in Systems to change every block's drops. Runs: on the region
// tick.
type DropsFunc func(s *Host, block uint32, c *loot.Context) ([]ItemStack, int32)

// blockDrops is what a player's break of the block at pos throws out: the Drops
// system if vanilla's rule lets it drop, then the event. BDS reads the item after
// wearing it, so a tool that just broke no longer harvests.
func (p *Player) blockDrops(r *world.Region, pos cube.Pos, block uint32) ([]BlockDrop, int32) {
	g := p.s.game
	var drops []BlockDrop
	var xp int32
	harvest := false
	if !p.creative() {
		if worn, ok := p.breakInfo(r, pos); ok && g.harvests(&worn) && p.s.rules().DoTileDrops {
			harvest = true
			var items []ItemStack
			items, xp = g.sys.Drops(p.s, block, p.breakContext(r, pos))
			items = p.s.blockEntityDrops(r, pos, items)
			items = p.hiveSilkDrops(r, pos, block, items)
			drops = make([]BlockDrop, 0, len(items))
			for _, it := range items {
				drops = append(drops, NewBlockDrop(r, pos, it))
			}
		}
	}
	// A creative player's break leaves nothing, but BDS still drops a box with items in it
	if c := p.s.chestAt(r, pos); p.creative() && p.s.rules().DoTileDrops && c != nil && c.shulker && !container.SlotsEmpty(c.items[:]) {
		items, _ := g.sys.Drops(p.s, block, p.breakContext(r, pos))
		for _, it := range p.s.shulkerDrops(r, pos, items) {
			drops = append(drops, NewBlockDrop(r, pos, it))
		}
	}
	if d, ok := p.hiveCreativeDrop(r, pos, block); ok {
		drops = append(drops, d)
	}
	if g.dropsEv.Has() {
		e := BlockDropsEvent{Player: p, Region: r, Pos: pos, Block: block, Item: p.inventory.Held(), Harvest: harvest, Drops: drops, XP: xp}
		g.dropsEv.fire(&e)
		if e.Cancelled() {
			return nil, 0
		}
		return e.Drops, e.XP
	}
	return drops, xp
}

// rollDrops rolls what a block drops: by a plugin's rule, or else BDS's.
func (s *Host) rollDrops(block string, c *loot.Context) loot.Result {
	rule, ok := s.game.dropRules.Get()[block]
	switch {
	case !ok:
		return s.drops.Roll(block, c)
	case rule == nil:
		return loot.Result{}
	}
	return rule(c)
}

// vanillaDrops is BDS's getResourceDrops, through its drop rule.
func vanillaDrops(s *Host, block uint32, c *loot.Context) ([]ItemStack, int32) {
	c.State = func(name string) (int32, bool) { return blockStateNumber(s.reg.Blocks.States(block), name) }
	res := s.rollDrops(s.reg.Blocks.Name(block), c)
	items := make([]ItemStack, 0, len(res.Stacks))
	for _, d := range res.Stacks {
		if it, ok := s.dropStack(block, d); ok {
			items = append(items, it)
		}
	}
	return items, res.XP
}

// blockStateNumber reads a state value as a number, as BDS stores all of them.
func blockStateNumber(states map[string]any, name string) (int32, bool) {
	switch v := states[name].(type) {
	case int32:
		return v, true
	case uint8:
		return int32(v), true
	case bool:
		if v {
			return 1, true
		}
		return 0, true
	case string:
		// Seagrass's type is the only text state a rule reads, and only
		// against BDS's first value, "default".
		if v == statename.ValueDefault {
			return 0, true
		}
		return 1, true
	}
	return 0, false
}

// blockItem is one of the block's item, with the block's default state as a mined or
// crafted one carries, so the two stack.
func (s *Host) blockItem(name string) ItemStack {
	if it, ok := s.dropStack(0, loot.Stack{Name: name, Count: 1}); ok {
		return it
	}
	return item.New(name, 1, 0)
}

// dropStack turns a dropped stack into an item. A block item carries its block's
// state, and an item the registry does not know does not drop.
func (s *Host) dropStack(block uint32, d loot.Stack) (ItemStack, bool) {
	if _, ok := s.reg.Items.ByName(d.Name); !ok {
		return ItemStack{}, false
	}
	blocks := s.reg.Blocks
	it := item.New(d.Name, uint8(min(d.Count, 255)), 0) //nolint:gosec // bounded just here
	if id, ok := blocks.Block(d.Name); ok {
		if len(d.KeepStates) > 0 {
			states := maps.Clone(blocks.States(id))
			for _, k := range d.KeepStates {
				if v, ok := blocks.States(block)[k]; ok {
					states[k] = v
				}
			}
			if kept, ok := blocks.StateID(d.Name, states); ok {
				id = kept
			}
		}
		it.Block = map[string]any{nbtkey.BlockName: blocks.Name(id), nbtkey.States: blocks.States(id), nbtkey.Version: blocks.Version(id)}
	}
	if d.CustomName != "" {
		it = it.WithTag(nbtkey.Display, map[string]any{nbtkey.Name: d.CustomName})
	}
	return it, true
}

// breakContext is the drop context of a player's break: the held item's Silk Touch,
// Fortune, name and tags, and the name of the block entity at pos.
func (p *Player) breakContext(r *world.Region, pos cube.Pos) *loot.Context {
	return p.s.toolContext(r, pos, p.inventory.Held())
}

// toolContext is breakContext for any tool.
func (s *Host) toolContext(r *world.Region, pos cube.Pos, held ItemStack) *loot.Context {
	c := &loot.Context{Rand: r.Rand(), Tool: held.Name, CustomName: customNameAt(r, pos)}
	held.EachEnchant(func(id, level int16) {
		e, ok := s.game.enchant(id)
		if !ok || !minesEnchanted(held) {
			return
		}
		if e.SilkTouch {
			c.Silk = level > 0
		}
		if e.Fortune {
			c.Fortune = int32(level)
		}
	})
	if t, ok := s.reg.Items.ByName(held.Name); ok {
		c.ToolTags = t.Tags
	}
	return c
}

// customNameAt returns the saved name of the block entity at pos.
func customNameAt(r *world.Region, pos cube.Pos) string {
	be, ok := r.BlockEntity(pos)
	if !ok {
		return ""
	}
	name, _ := be.SaveData(pos)[nbtkey.CustomName].(string)
	return name
}

// FallBlock breaks a block that lost what held it: BDS's destroyBlock with drops,
// through the Drops system. No player broke it, so no break or drops event fires.
// With dotiledrops off it leaves nothing. Runs: on the region tick.
func (s *Host) FallBlock(r *world.Region, pos cube.Pos, block uint32) {
	items, _ := s.game.sys.Drops(s, block, &loot.Context{Rand: r.Rand()})
	items = s.blockEntityDrops(r, pos, items)
	if !s.rules().DoTileDrops {
		items = nil
	}
	if r.SetBlock(pos, 0, s.reg.Blocks.Air()) {
		r.UpdateNeighbours(pos)
	}
	levelEvent(r, pos, blockCenter(pos), packet.LevelEventParticlesDestroyBlock, int32(s.reg.Blocks.Hash(block))) //nolint:gosec // hashes are sent as int32
	for _, it := range items {
		d := NewBlockDrop(r, pos, it)
		s.spawnItemFor(r, d.Stack, d.Pos, d.Velocity, d.PickupDelay, 0)
	}
	s.releaseSilverfish(r, pos, block)
}

// PopBlock throws out the drops of block at pos without removing it, playing nothing: BDS's
// spawnResources with a chance of 1, as water popping a crop or a torch does. Runs: owner of
// the chunk.
func (s *Host) PopBlock(r *world.Region, pos cube.Pos, block uint32) {
	if !s.rules().DoTileDrops {
		return
	}
	items, _ := s.game.sys.Drops(s, block, &loot.Context{Rand: r.Rand()})
	for _, it := range items {
		d := NewBlockDrop(r, pos, it)
		s.spawnItemFor(r, d.Stack, d.Pos, d.Velocity, d.PickupDelay, 0)
	}
}

// throwDrops puts the drops in the world.
func (s *Host) throwDrops(r *world.Region, drops []BlockDrop) {
	for _, d := range drops {
		if !d.Stack.Empty() {
			s.spawnItemFor(r, d.Stack, d.Pos, d.Velocity, d.PickupDelay, 0)
		}
	}
}

// dropOffset is where in a block, on one axis, a dropped item appears.
func dropOffset(w world.Place) float32 {
	return w.Rand().Float32()*dropSpan + dropInset
}

// dropDrift is how fast a dropped item starts to drift on one axis.
func dropDrift(w world.Place) float32 {
	return w.Rand().Float32()*dropDriftSpan - dropDriftSpan/2
}
