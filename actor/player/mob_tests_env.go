package player

import (
	"github.com/helix-bedrock/entity/filtername"
	"github.com/helix-bedrock/protocol"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// What the mob filter tests ask the engine: the world around a mob (mob.Env) and a player
// (mob.PlayerInfo). Read while mobs think: only reads.

// BiomeTags are the tags of the biome at pos, vanilla's from helix-data.
func (s *Host) BiomeTags(r *world.Region, pos cube.Pos) ([]string, bool) {
	id, ok := r.Biome(pos)
	if !ok {
		return nil, false
	}
	if sg := s.spawning; sg != nil {
		if tags, ok := sg.tags[id]; ok {
			return tags, true
		}
	}
	b, ok := s.reg.Biomes.ByID(id)
	return b.Tags, ok
}

// SnowCovered implements mob.SnowEnv: the biome at pos has snow cover, as BDS's
// is_snow_covered reads it (the least snow that settles there is above 0).
func (s *Host) SnowCovered(r *world.Region, pos cube.Pos) (covered, ok bool) {
	id, ok := r.Biome(pos)
	if !ok || s.spawning == nil {
		return false, ok
	}
	return s.spawning.snowy[id], true
}

// BiomeName is the name of the biome at pos.
func (s *Host) BiomeName(r *world.Region, pos cube.Pos) (string, bool) {
	id, ok := r.Biome(pos)
	if !ok {
		return "", false
	}
	b, ok := s.reg.Biomes.ByID(id)
	return b.Name, ok
}

// Temperature is the biome's temperature at pos as the weather reads it, lowered with
// height; without the chunk weather, the biome's own temperature.
func (s *Host) Temperature(r *world.Region, pos cube.Pos) (float32, bool) {
	if c := s.chunkWeather.Load(); c != nil {
		return c.Temperature(r, pos)
	}
	id, ok := r.Biome(pos)
	if !ok {
		return 0, false
	}
	b, ok := s.reg.Biomes.ByID(id)
	return b.Temperature, ok
}

// BiomeRains reports that the biome at pos has rain.
func (s *Host) BiomeRains(r *world.Region, pos cube.Pos) bool {
	id, ok := r.Biome(pos)
	if !ok {
		return false
	}
	b, ok := s.reg.Biomes.ByID(id)
	return ok && b.Rain
}

// RedstonePower is the power of the redstone at pos and around it, 0 to 15.
func (s *Host) RedstonePower(r *world.Region, pos cube.Pos) int32 {
	if s.circuits.PowerAt == nil {
		return 0
	}
	return s.circuits.PowerAt(r, pos)
}

// DayTime is the overworld clock's time.
func (s *Host) DayTime() int32 {
	if s.clock == nil {
		return 0
	}
	return s.clock.Time()
}

// --- mob.PlayerInfo ---

func (a playerActor) Sneaking() bool  { return a.p.Moving(MoveSneaking) }
func (a playerActor) Sprinting() bool { return a.p.Moving(MoveSprinting) }

// ContainerOpen answers has_container_open as BDS 1.26.60: a window of the plain
// container type (chests, barrels, shulker boxes, ender chests, chest carts and boats) is
// open.
func (a playerActor) ContainerOpen() bool {
	w := &a.p.window
	return w.open && w.window == byte(protocol.ContainerTypeContainer)
}

// HasAbility answers the ability names BDS's has_ability test takes.
func (a playerActor) HasAbility(name string) bool {
	ab, ok := abilityNamed(name)
	return ok && a.p.abilities.Flag(ab)
}

// Equipment appends the items in the slots a filter domain names.
func (a playerActor) Equipment(domain string, dst []string) []string {
	a.eachEquipped(domain, func(s ItemStack) { dst = append(dst, s.Name) })
	return dst
}

// EquipmentEnchanted reports an item with the enchantment in the slots a filter domain names.
func (a playerActor) EquipmentEnchanted(domain, enchantment string) bool {
	has := false
	a.eachEquipped(domain, func(s ItemStack) { has = has || a.p.s.stackEnchanted(s, enchantment) })
	return has
}

// eachEquipped hands fn the items in the slots a filter domain names. Matching BDS, the hands are
// both hands, and any slot is the hands and the armour, never the rest of the inventory.
func (a playerActor) eachEquipped(domain string, fn func(s ItemStack)) {
	p := a.p
	slot := func(inv *Inventory, i int) {
		if inv != nil && i < inv.Size() {
			if s := inv.Item(i); !s.Empty() {
				fn(s)
			}
		}
	}
	mainHand := func() {
		if s := p.Held(); !s.Empty() {
			fn(s)
		}
	}
	armour := func() {
		for i := range p.Armour().Size() {
			slot(p.Armour(), i)
		}
	}
	switch domain {
	case filtername.DomainMainHand, filtername.DomainInteractionHand:
		mainHand()
	case filtername.DomainOffhand:
		slot(p.Offhand(), 0)
	case filtername.DomainHand:
		mainHand()
		slot(p.Offhand(), 0)
	case filtername.DomainHead:
		slot(p.Armour(), 0)
	case filtername.DomainTorso:
		slot(p.Armour(), 1)
	case filtername.DomainLeg:
		slot(p.Armour(), 2)
	case filtername.DomainFeet:
		slot(p.Armour(), 3)
	case filtername.DomainArmor:
		armour()
	case filtername.DomainInventory:
		for _, s := range p.inventories().main.Items() {
			if !s.Empty() {
				fn(s)
			}
		}
	case filtername.DomainAny:
		mainHand()
		slot(p.Offhand(), 0)
		armour()
	}
}

// ItemTags are an item's tags from the registry.
func (a playerActor) ItemTags(item string) []string {
	t, ok := a.p.s.reg.Items.ByName(item)
	if !ok {
		return nil
	}
	return t.Tags
}
