package player

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/nbtkey"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
)

// eggOfMob is the spawn egg of each mob whose egg is not named after it.
var eggOfMob = map[string]string{
	entityname.EvocationIllager: itemname.EvokerSpawnEgg,
	entityname.Tropicalfish:     itemname.TropicalFishSpawnEgg,
	entityname.VillagerV2:       itemname.VillagerSpawnEgg,
	entityname.ZombieVillagerV2: itemname.ZombieVillagerSpawnEgg,
}

// spawnEggOf is the spawn egg of the mob type typ, "" when it has none.
func (s *Host) spawnEggOf(typ string) string {
	egg, ok := eggOfMob[typ]
	if !ok {
		egg = typ + "_spawn_egg"
	}
	if _, ok := s.reg.Items.ByName(egg); !ok {
		return ""
	}
	return egg
}

// pickedActorItem is the item picking an entity gives, as BDS's fixed table by entity type
// makes it: a boat or minecart gives its own item, an armor stand, painting or end crystal
// its item, any other mob its spawn egg. Players, items, projectiles, item frames and leash
// knots give nothing. With data, a chest boat or chest minecart carries its contents.
func (s *Host) pickedActorItem(owner any, withData bool) (ItemStack, bool) {
	var (
		name  string
		chest *Chest
	)
	switch o := owner.(type) {
	case *Boat:
		if o.gone {
			return ItemStack{}, false
		}
		name, chest = boatItemName(o.wood, o.chest != nil), o.chest
	case *Minecart:
		if o.gone {
			return ItemStack{}, false
		}
		name = o.spec.id
		if name == nameChestMinecart {
			chest = o.chest
		}
	case *Painting:
		name = itemname.Painting
	case *EndCrystal:
		name = itemname.EndCrystal
	case *Mob:
		if o.gone {
			return ItemStack{}, false
		}
		typ := o.m.Type()
		if typ == entityname.ArmorStand {
			name = itemname.ArmorStand
		} else {
			name = s.spawnEggOf(typ)
		}
	}
	if name == "" {
		return ItemStack{}, false
	}
	if _, ok := s.reg.Items.ByName(name); !ok {
		return ItemStack{}, false
	}
	stack := ItemStack{Name: name, Count: 1}
	if withData && chest != nil {
		items := []any{}
		for i, it := range chest.items {
			if !it.Empty() {
				items = append(items, it.nbt(i, true))
			}
		}
		stack.Tag = map[string]any{
			nbtkey.Items:   items,
			nbtkey.Display: map[string]any{nbtkey.Lore: []any{pickDataLore}},
		}
	}
	return stack, true
}

// handleActorPick is BDS's handler for picking an entity. Like BDS it checks no reach and
// reads the hotbar slot from the player, not the packet. A creative player gets the item; any
// other player only selects a matching stack already carried.
func handleActorPick(p *Player, pk *packet.ActorPickRequest) {
	if p.entity == nil || p.dead() {
		return
	}
	r := p.entity.Region()
	if r == nil {
		return
	}
	stack, ok := p.s.pickedActorItem(p.s.entityByID(r, behavior.ID(pk.EntityUniqueID)), pk.WithData)
	if !ok {
		return
	}
	stack = p.s.freshStack(stack)
	inv := &p.inventory
	if inv.findPicked(stack) == int(inv.held) {
		return
	}
	if !inv.pick(stack, p.creative()) {
		return
	}
	p.Inventory().sendAll(p, false)
	p.sendHotBar()
	p.sendEquipment()
}
