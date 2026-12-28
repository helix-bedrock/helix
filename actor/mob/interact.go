package mob

import (
	"encoding/json"
	"math"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/filtername"
	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/protocol/packet"
)

// This file is what a player's use of a mob does beside its component's own work: the item an allay
// is given and gives back, the particles, and the game event that is heard. As BDS 1.26.70.

// Interaction is the item work of one minecraft:interact interaction.
type Interaction struct {
	UseItem bool `json:"use_item"`
	// Admire and Barter hand the held item to the mob's admire_item and barter
	// (mob_piglin.go).
	Admire bool `json:"admire"`
	Barter bool `json:"barter"`
	// HealthAmount heals the mob (an iron ingot repairs an iron golem by 25).
	HealthAmount float32 `json:"health_amount"`
	// TransformToItem is what the used item becomes, as "name:aux".
	TransformToItem string          `json:"transform_to_item"`
	HurtItem        int32           `json:"hurt_item"`
	Swing           bool            `json:"swing"`
	PlaySounds      json.RawMessage `json:"play_sounds"`
	// EquipItemSlot puts the held item in that inventory slot; DropItemSlot drops what the
	// slot holds DropItemYOffset above the mob's feet.
	EquipItemSlot   string   `json:"equip_item_slot"`
	DropItemSlot    string   `json:"drop_item_slot"`
	DropItemYOffset *float32 `json:"drop_item_y_offset"`
	// RepairEntityItem takes Amount damage off what the mob wears in Slot.
	RepairEntityItem *struct {
		Slot   string `json:"slot"`
		Amount int32  `json:"amount"`
	} `json:"repair_entity_item"`
	SpawnItems *struct {
		Table   string   `json:"table"`
		YOffset *float32 `json:"y_offset"`
	} `json:"spawn_items"`
	// AddItems is a loot table whose items the player gets (a mooshroom's stew).
	AddItems struct {
		Table string `json:"table"`
	} `json:"add_items"`
	// GiveItem puts one of the held item into the mob's empty hand, TakeItem what the mob holds
	// into the player's empty one (an allay).
	GiveItem bool `json:"give_item"`
	TakeItem bool `json:"take_item"`
	// Vibration is the game event heard from the mob.
	Vibration string `json:"vibration"`
	// Particles show as the interaction starts.
	Particles struct {
		Type    string  `json:"particle_type"`
		YOffset float32 `json:"particle_y_offset"`
		Towards bool    `json:"particle_offset_towards_interactor"`
		// Copper is what happened to a copper golem's skin, shown in place of a particle type: wax_on,
		// wax_off or scrape.
		Copper string `json:"copper_event"`
	} `json:"particle_on_start"`
	// MarkVariant is the mob's mark variant before on_interact ran, which takes the flower a
	// mooshroom was fed; add_items still gives that flower's stew.
	MarkVariant int32 `json:"-"`
}

// Sounds reads play_sounds, one name or a list.
func (it *Interaction) Sounds() []string {
	if len(it.PlaySounds) == 0 {
		return nil
	}
	var one string
	if json.Unmarshal(it.PlaySounds, &one) == nil {
		return []string{one}
	}
	var list []string
	_ = json.Unmarshal(it.PlaySounds, &list)
	return list
}

// refusesGift reports an interaction that would give a mob with a full hand another item: it does
// not run, so the item is used on the mob as if the interaction were not there.
func (m *Mob) refusesGift(raw json.RawMessage, player behavior.Actor, now uint64) bool {
	var i Interaction
	if json.Unmarshal(raw, &i) != nil || !i.GiveItem || m.Equipment(EquipMainhand).Empty() {
		return false
	}
	h, ok := player.(interface {
		Equipment(domain string, dst []string) []string
	})
	if !ok {
		return false
	}
	held := h.Equipment(filtername.DomainMainHand, nil)
	return len(held) > 0 && !m.Doubles(held[0], now)
}

// HandGiven is the mob taking an item a player gave it into its hand: it follows the player from now on.
func (m *Mob) HandGiven(player behavior.ID) {
	m.SetFlag(behavior.FlagUsingItem, true)
	m.playSoundNamed(packet.SoundEventItemGiven, m.Eyes())
	m.SetOwner(player)
}

// HandTaken is a player taking back what the mob held: it follows nobody.
func (m *Mob) HandTaken() {
	m.SetFlag(behavior.FlagUsingItem, false)
	m.playSoundNamed(packet.SoundEventItemTaken, m.Eyes())
	m.SetOwner(behavior.NoID)
}

// InteractVibration posts the game event of a player's use of the mob, heard from the mob: an
// interaction's vibration, entity_interact for none named.
func (m *Mob) InteractVibration(name string) {
	switch name {
	case "":
		name = gameevent.EntityInteract.String()
	case noVibration:
		return
	}
	m.postGameEvent(name, m.body.Pos)
}

// noVibration is the vibration of an interaction nothing hears.
const noVibration = "none"

// InteractParticlesAt is where an interaction's particles show: up above the middle of the mob's body and,
// towards the player's head when asked, one block nearer to it.
func (m *Mob) InteractParticlesAt(up float32, towards bool, head behavior.Vec3) behavior.Vec3 {
	p := m.BodyCentre()
	p.Y += up
	if !towards {
		return p
	}
	dx, dy, dz := head.X-p.X, head.Y-p.Y, head.Z-p.Z
	d := float32(math.Sqrt(float64(dx*dx + dy*dy + dz*dz)))
	if d < nearestParticle {
		return p
	}
	return behavior.Vec3{X: p.X + dx/d, Y: p.Y + dy/d, Z: p.Z + dz/d}
}

// nearestParticle is how near the head the particles stay where they are.
const nearestParticle = 0.0001
