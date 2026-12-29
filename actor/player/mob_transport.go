package player

import (
	"slices"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// The containers' side of minecraft:behavior.transport_items (mob.TransportEnv): which block
// entities a mob may carry items between, what a take or place moves, and the lid a mob
// holds open.
//
// The goal and its searching are read from BDS; how many items a take moves and when a
// place is allowed are not, and follow the component's settings as documented: a take
// moves up to max_stack_size of the first stack the item lists allow; a place needs the
// same item in the container (with_matching), that or an empty container
// (with_matching_or_empty), or nothing (any), and what does not fit stays in the hand.

// BDS's block entity types of the containers the goal uses.
const (
	blockActorChest   = 2
	blockActorShulker = 25
	blockActorBarrel  = 42
)

// mobPos is a block position as the mobs have it.
func mobPos(p cube.Pos) behavior.Pos {
	return behavior.Pos{X: int32(p[0]), Y: int32(p[1]), Z: int32(p[2])} //nolint:gosec // block positions fit int32
}

// transportChest is the chest at p a mob can carry items to or from, with its kind.
func (s *Host) transportChest(r *world.Region, pos cube.Pos) (*Chest, int32) {
	c := s.chestAt(r, pos)
	switch {
	case c == nil || c.ender || c.cart != nil || c.boat != nil:
		return nil, 0
	case c.shulker:
		return c, blockActorShulker
	case c.machine != nil:
		if c.machine.barrel {
			return c, blockActorBarrel
		}
		return nil, 0
	}
	return c, blockActorChest
}

func (s *Host) transportContainer(r *world.Region, c *Chest, pos cube.Pos, kind int32) behavior.TransportContainer {
	t := behavior.TransportContainer{Pos: mobPos(pos), Kind: kind, CanOpen: c.canOpen(r, pos)}
	lead, follower := c.halves(r)
	if follower != nil {
		o := lead
		if c == lead {
			o = follower
		}
		t.Pair, t.HasPair = mobPos(o.pos), true
		t.CanOpen = t.CanOpen && o.canOpen(r, o.pos)
	}
	t.Viewers = int32(len(lead.viewers)) + lead.mobViewers //nolint:gosec // few viewers
	return t
}

// TransportContainers implements mob.TransportEnv.
func (s *Host) TransportContainers(r *world.Region, dst []behavior.TransportContainer, b behavior.Box) []behavior.TransportContainer {
	lo := cube.Pos{int(floorInt(b.Min.X)), int(floorInt(b.Min.Y)), int(floorInt(b.Min.Z))}
	hi := cube.Pos{int(floorInt(b.Max.X)), int(floorInt(b.Max.Y)), int(floorInt(b.Max.Z))}
	r.BlockEntitiesIn(lo, hi, func(pos cube.Pos, _ world.BlockEntity) {
		if c, kind := s.transportChest(r, pos); c != nil {
			dst = append(dst, s.transportContainer(r, c, pos, kind))
		}
	})
	return dst
}

// TransportContainer implements mob.TransportEnv.
func (s *Host) TransportContainer(r *world.Region, p behavior.Pos) (behavior.TransportContainer, bool) {
	pos := cube.Pos{int(p.X), int(p.Y), int(p.Z)}
	c, kind := s.transportChest(r, pos)
	if c == nil {
		return behavior.TransportContainer{}, false
	}
	return s.transportContainer(r, c, pos, kind), true
}

// transportAllowed reports that the rules let a mob take the stack.
func (s *Host) transportAllowed(it behavior.Item, rules behavior.TransportRules) bool {
	matches := func(d string) bool { return itemRules{s}.Matches(d, it) }
	if len(rules.AllowedItems) != 0 {
		return slices.ContainsFunc(rules.AllowedItems, matches)
	}
	return !slices.ContainsFunc(rules.DisallowedItems, matches)
}

// transport plans, and with apply does, a take from the chest at p or a place in it.
func (s *Host) transport(r *world.Region, p behavior.Pos, hand behavior.Item, rules behavior.TransportRules, place, apply bool) (behavior.Item, bool) {
	c, _ := s.transportChest(r, cube.Pos{int(p.X), int(p.Y), int(p.Z)})
	if c == nil {
		return hand, false
	}
	inv := c.Inventory(r)
	if inv == nil {
		return hand, false
	}
	size := inv.Size()
	if !place {
		if !hand.Empty() {
			return hand, false
		}
		for i := range size {
			st := inv.Item(i)
			if st.Empty() || !s.transportAllowed(mobItem(st), rules) {
				continue
			}
			take := st
			take.Count = uint8(min(int32(st.Count), max(rules.MaxStackSize, 1))) //nolint:gosec // at most the stack
			if apply {
				st.Count -= take.Count
				if st.Count == 0 {
					st = ItemStack{}
				}
				inv.SetItem(i, st)
			}
			return mobItem(take), true
		}
		return hand, false
	}
	held := realStack(hand)
	if held.Empty() || c.shulker && item.ShulkerBox(held.Name) {
		// A shulker box never goes into a shulker box.
		return hand, false
	}
	matching, empty := false, true
	room := 0
	limit := int(held.MaxStack(s.reg))
	for i := range size {
		st := inv.Item(i)
		switch {
		case st.Empty():
			room += limit
		case st.StacksWith(held):
			matching, empty = true, false
			room += max(limit-int(st.Count), 0)
		default:
			empty = false
		}
	}
	switch rules.PlaceStrategy {
	case behavior.TransportPlaceWithMatching:
		if !matching {
			return hand, false
		}
	case behavior.TransportPlaceWithMatchingOrEmpty:
		if !matching && !empty {
			return hand, false
		}
	}
	if room == 0 {
		return hand, false
	}
	left := held
	if apply {
		left = inv.AddItem(held)
	} else if left.Count = uint8(max(int(held.Count)-room, 0)); left.Count == 0 { //nolint:gosec // at most the stack
		left = ItemStack{}
	}
	return mobItem(left), true
}

// PlanTransport implements mob.TransportEnv.
func (s *Host) PlanTransport(r *world.Region, p behavior.Pos, hand behavior.Item, rules behavior.TransportRules, place bool) (behavior.Item, bool) {
	return s.transport(r, p, hand, rules, place, false)
}

// DoTransport implements mob.TransportEnv.
func (s *Host) DoTransport(r *world.Region, p behavior.Pos, hand behavior.Item, rules behavior.TransportRules, place bool) {
	s.transport(r, p, hand, rules, place, true)
}

// HoldContainer implements mob.TransportEnv: a mob counts as one more viewer of the chest,
// so its lid opens with the first and shuts with the last.
func (s *Host) HoldContainer(r *world.Region, p behavior.Pos, open bool) {
	c, _ := s.transportChest(r, cube.Pos{int(p.X), int(p.Y), int(p.Z)})
	if c == nil {
		return
	}
	lead, _ := c.halves(r)
	if open {
		lead.mobViewers++
		lead.used()
		if lead.mobViewers == 1 && len(lead.viewers) == 0 {
			lead.open = true
			lead.blockEvent(r)
			lead.barrelOpen(r, true)
		}
	} else if lead.mobViewers > 0 {
		lead.mobViewers--
		if lead.mobViewers == 0 && len(lead.viewers) == 0 {
			lead.open = false
			lead.blockEvent(r)
			lead.barrelOpen(r, false)
		}
	}
	lead.viewersChanged(r)
}
