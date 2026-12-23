package player

import (
	"strings"

	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"

	"github.com/helix-bedrock/helix-data/blockname"

	"github.com/helix-bedrock/helix-data/itemname"
)

// How far from a block BDS lets a player pick it, measured to the block's corner.
const (
	pickReach         = 8.7
	pickReachCreative = 14.0
)

// unpickable blocks answer no to BDS's pick check.
var unpickable = map[string]bool{
	blockname.Air: true, blockname.Fire: true, blockname.SoulFire: true,
}

// pickedAs is the item of each block that looks like another's: what is lit or powered gives
// the plain item. BDS's block classes override their pick item for these; the names here are
// read from Helix's block list, not from each override.
var pickedAs = map[string]string{
	blockname.StandingBanner: itemname.Banner, blockname.WallBanner: itemname.Banner,
	blockname.PoweredRepeater:         itemname.Repeater,
	blockname.PoweredComparator:       itemname.Comparator,
	blockname.LitFurnace:              blockname.Furnace,
	blockname.LitSmoker:               blockname.Smoker,
	blockname.LitBlastFurnace:         blockname.BlastFurnace,
	blockname.LitRedstoneLamp:         blockname.RedstoneLamp,
	blockname.LitRedstoneOre:          blockname.RedstoneOre,
	blockname.LitDeepslateRedstoneOre: blockname.DeepslateRedstoneOre,
	blockname.UnlitRedstoneTorch:      blockname.RedstoneTorch,
	blockname.FrostedIce:              blockname.Ice,
}

// pickedItem is the item picking block gives: one, as BDS makes it.
func (s *Host) pickedItem(block uint32) (ItemStack, bool) {
	name := s.reg.Blocks.Name(block)
	if unpickable[name] {
		return ItemStack{}, false
	}
	item := name
	as, picked := pickedAs[name]
	switch {
	case picked:
		item = as
	case isSignBlock(name):
		item = signItemOf(name)
	case strings.Contains(name, "double_") && strings.HasSuffix(name, "_slab"):
		item = strings.Replace(name, "double_", "", 1)
	default:
		for planted, placed := range plantedBlocks {
			if placed == name {
				item = planted
				break
			}
		}
	}
	if _, ok := s.reg.Items.ByName(item); !ok {
		return ItemStack{}, false
	}
	stack := ItemStack{Name: item, Count: 1}
	if id, ok := s.reg.Blocks.Block(item); ok {
		stack.Block = map[string]any{nbtkey.BlockName: item, nbtkey.States: s.reg.Blocks.States(id), nbtkey.Version: s.reg.Blocks.Version(id)}
	}
	return stack, true
}

// findPicked is where the inventory holds s: the held slot first, as BDS looks, then in order.
// As BDS, the tag counts, so a block picked with its data is not one picked without.
func (inv *playerItems) findPicked(s ItemStack) int {
	matches := func(o ItemStack) bool {
		return !o.Empty() && o.Name == s.Name && o.Meta == s.Meta && tagsEqual(o.Tag, s.Tag)
	}
	if matches(inv.main[inv.held]) {
		return int(inv.held)
	}
	for i := range inv.main {
		if matches(inv.main[i]) {
			return i
		}
	}
	return -1
}

// lockedInSlot says the stack may not leave its slot.
func lockedInSlot(s ItemStack) bool {
	lock, _ := s.Tag[nbtkey.ItemLock].(uint8)
	return lock == itemLockInSlot
}

// pick is BDS's pick into the inventory. What the inventory holds comes to the hotbar: selected
// there, else swapped with an empty hotbar slot, else with the held slot. Only creative makes
// the item: in an empty hotbar slot, else in the held slot, whose stack moves to an empty slot
// or is lost if there is none. It reports whether anything changed.
func (inv *playerItems) pick(s ItemStack, creative bool) bool {
	free := inv.freeSlot()
	hotbarFree := free >= 0 && free < hotbarSize
	at := inv.findPicked(s)
	switch {
	case at >= 0 && at < hotbarSize:
		inv.held = uint8(at) //nolint:gosec // below hotbarSize
		return true
	case at >= 0:
		to := int(inv.held)
		if hotbarFree {
			to = free
		} else if lockedInSlot(inv.main[to]) {
			return false
		}
		inv.main[at], inv.main[to] = inv.main[to], inv.main[at]
		inv.held = uint8(to) //nolint:gosec // below hotbarSize
		return true
	case !creative:
		return false
	}
	to := int(inv.held)
	if hotbarFree {
		to = free
	} else {
		if lockedInSlot(inv.main[to]) {
			return false
		}
		if free >= 0 {
			inv.main[free] = inv.main[to]
		}
	}
	inv.main[to] = s
	inv.held = uint8(to) //nolint:gosec // below hotbarSize
	return true
}

// handleBlockPick is BDS's handler for picking a block. The hotbar slot is not used: BDS reads
// it from the player. A pick with the block's data (Ctrl + pick block) puts the block
// entity's data on the item (withBlockData).
func handleBlockPick(p *Player, pk *packet.BlockPickRequest) {
	if p.entity == nil || p.dead() {
		return
	}
	r := p.entity.Region()
	if r == nil {
		return
	}
	pos := cube.Pos{int(pk.Position[0]), int(pk.Position[1]), int(pk.Position[2])}
	block, ok := r.Block(pos, 0)
	if !ok {
		return
	}
	stack, ok := p.s.pickedItem(block)
	if !ok {
		return
	}
	// A banner comes with its colour and patterns, as BDS's asItemInstance gives it.
	stack = bannerDrops(r, pos, []ItemStack{stack})[0]
	if pk.AddBlockNBT {
		stack = withBlockData(r, pos, stack)
	}
	creative := p.creative()
	reach := float32(pickReach)
	if creative {
		reach = pickReachCreative
	}
	at := p.entity.Position()
	dx, dy, dz := at[0]-float32(pos[0]), at[1]-float32(pos[1]), at[2]-float32(pos[2])
	if dx*dx+dy*dy+dz*dz > reach*reach {
		return
	}
	stack = p.s.freshStack(stack)
	inv := &p.inventory
	if inv.findPicked(stack) == int(inv.held) {
		// Already in hand: nothing changes.
		return
	}
	if !inv.pick(stack, creative) {
		return
	}
	// BDS sends GuiDataPickItem with the item's localised name before the inventory. Helix
	// has no localised names, so it sends none and leaves the name to the client, which shows
	// it when the held item changes (as PowerNukkitX does).
	p.Inventory().sendAll(p, false)
	p.sendHotBar()
	p.sendEquipment()
}
