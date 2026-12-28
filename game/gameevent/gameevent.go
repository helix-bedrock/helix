// Package gameevent is vanilla's game events, the things that happen which sculk hears: each
// one's number, its name in entity definitions, what silences it and the frequency a sculk sensor
// gives for it. It is alone so that players, mobs and blocks name the same events.
//
// All values are plain and safe to use from any goroutine.
//
// API: advanced (may change with Minecraft versions).
package gameevent

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/identifier"
)

// ID is a game event's number, as BDS 1.26.70's table has it. 0 is no event.
type ID int32

// The game events.
const (
	// BlockActivate is a block switching on.
	BlockActivate ID = 1
	// BlockAttach is a block tied to another, as a tripwire to its hook.
	BlockAttach ID = 2
	// BlockChange is a block changing its state.
	BlockChange ID = 3
	// BlockClose is a door, trapdoor or gate closing.
	BlockClose ID = 4
	// BlockDeactivate is a block switching off.
	BlockDeactivate ID = 5
	// BlockDestroy is a block broken.
	BlockDestroy ID = 6
	// BlockDetach is a block coming loose from another.
	BlockDetach ID = 7
	// BlockOpen is a door, trapdoor or gate opening.
	BlockOpen ID = 8
	// BlockPlace is a block placed.
	BlockPlace ID = 9
	// Bounce is something bouncing.
	Bounce ID = 10
	// ContainerClose is a container closed.
	ContainerClose ID = 11
	// ContainerOpen is a container opened.
	ContainerOpen ID = 12
	// DispenseFail is a dispenser with nothing to dispense.
	DispenseFail ID = 13
	// Drink is something drunk.
	Drink ID = 14
	// Eat is something eaten.
	Eat ID = 15
	// ElytraGlide is an entity gliding.
	ElytraGlide ID = 16
	// EntityDamage is an entity hurt.
	EntityDamage ID = 17
	// EntityDie is an entity dying.
	EntityDie ID = 18
	// EntityDismount is an entity getting off another.
	EntityDismount ID = 19
	// EntityInteract is an entity used.
	EntityInteract ID = 20
	// EntityMount is an entity getting on another.
	EntityMount ID = 21
	// EntityMove is a step.
	EntityMove ID = 22
	// EntityPlace is an entity put into the world.
	EntityPlace ID = 23
	// EntityRoar is a roar.
	EntityRoar ID = 24
	// EntityAct is an entity doing something of its own, as a wolf shaking itself dry.
	EntityAct ID = 25
	// Equip is armour put on.
	Equip ID = 26
	// Explode is an explosion.
	Explode ID = 27
	// Flap is a wing beat.
	Flap ID = 28
	// FluidPickup is a liquid taken.
	FluidPickup ID = 29
	// FluidPlace is a liquid placed.
	FluidPlace ID = 30
	// HitGround is a landing.
	HitGround ID = 31
	// ItemInteractFinish is an item used up to its end.
	ItemInteractFinish ID = 32
	// ItemInteractStart is an item starting to be used.
	ItemInteractStart ID = 33
	// LightningStrike is a lightning strike.
	LightningStrike ID = 34
	// MultiItemSwap is a stack going into or out of a block.
	MultiItemSwap ID = 35
	// NoteBlockPlay is a note block playing.
	NoteBlockPlay ID = 36
	// PistonContract is a piston pulling back.
	PistonContract ID = 37
	// PistonExtend is a piston pushing out.
	PistonExtend ID = 38
	// PrimeFuse is a fuse lit.
	PrimeFuse ID = 39
	// ProjectileLand is a projectile landing.
	ProjectileLand ID = 40
	// ProjectileShoot is a projectile shot.
	ProjectileShoot ID = 41
	// Resonate1 is an amethyst block passing on a vibration of frequency 1; those of 2 to 15
	// follow it.
	Resonate1 ID = 42
	// SculkTouch is sculk touched.
	SculkTouch ID = 57
	// TendrilsClicking is a sculk sensor's tendrils, which shriekers hear.
	TendrilsClicking ID = 58
	// Shear is shears used.
	Shear ID = 59
	// Shriek is a sculk shrieker.
	Shriek ID = 60
	// SingleItemSwap is one item going into or out of a block.
	SingleItemSwap ID = 61
	// Splash is a body getting into water or lava.
	Splash ID = 62
	// Swim is a stroke in water.
	Swim ID = 63
	// Teleport is a teleport.
	Teleport ID = 64
	// Unequip is armour taken off.
	Unequip ID = 65
)

// unequipFrequency is what BDS gives [Unequip]: it reads past the end of its table.
const unequipFrequency = 0x20001

// names are the events' names in entity definitions, without a namespace; the Resonate events
// have none here.
var names = [Unequip + 1]string{
	BlockActivate:      "block_activate",
	BlockAttach:        "block_attach",
	BlockChange:        "block_change",
	BlockClose:         "block_close",
	BlockDeactivate:    "block_deactivate",
	BlockDestroy:       "block_destroy",
	BlockDetach:        "block_detach",
	BlockOpen:          "block_open",
	BlockPlace:         "block_place",
	Bounce:             "bounce",
	ContainerClose:     "container_close",
	ContainerOpen:      "container_open",
	DispenseFail:       "dispense_fail",
	Drink:              "drink",
	Eat:                "eat",
	ElytraGlide:        "elytra_glide",
	EntityDamage:       "entity_damage",
	EntityDie:          "entity_die",
	EntityDismount:     "entity_dismount",
	EntityInteract:     "entity_interact",
	EntityMount:        "entity_mount",
	EntityMove:         "entity_move",
	EntityPlace:        "entity_place",
	EntityRoar:         "entity_roar",
	EntityAct:          "entity_act",
	Equip:              "equip",
	Explode:            "explode",
	Flap:               "flap",
	FluidPickup:        "fluid_pickup",
	FluidPlace:         "fluid_place",
	HitGround:          "hit_ground",
	ItemInteractFinish: "item_interact_finish",
	ItemInteractStart:  "item_interact_start",
	LightningStrike:    "lightning_strike",
	MultiItemSwap:      "multi_item_swap",
	NoteBlockPlay:      "note_block_play",
	PistonContract:     "piston_contract",
	PistonExtend:       "piston_extend",
	PrimeFuse:          "prime_fuse",
	ProjectileLand:     "projectile_land",
	ProjectileShoot:    "projectile_shoot",
	SculkTouch:         "sculk_touch",
	TendrilsClicking:   "sculk_sensor_tendrils_clicking",
	Shear:              "shear",
	Shriek:             "shriek",
	SingleItemSwap:     "single_item_swap",
	Splash:             "splash",
	Swim:               "swim",
	Teleport:           "teleport",
	Unequip:            "unequip",
}

// byName is names the other way round.
var byName = func() map[string]ID {
	m := make(map[string]ID, len(names))
	for id, name := range names {
		if name != "" {
			m[name] = ID(id) //nolint:gosec // few events
		}
	}
	return m
}()

// ByName is the event of a name, with or without the minecraft namespace; false if there is none.
func ByName(name string) (ID, bool) {
	id, ok := byName[identifier.Short(name)]
	return id, ok
}

// String is the event's name, "" for one without.
func (id ID) String() string {
	if id < 0 || int(id) >= len(names) {
		return ""
	}
	return names[id]
}

// Flags is what silences a game event.
type Flags uint8

// The flags of game events.
const (
	// Heard marks a vibration: what sculk sensors hear.
	Heard Flags = 1 << iota
	// SneakQuiet is not heard when the actor (or a projectile's owner) sneaks.
	SneakQuiet
	// DampedUnder is not heard when the actor stands on or in a damper.
	DampedUnder
	// DampedBlock is not heard when the event's block is a damper.
	DampedBlock
	// DampedActor is not heard when the actor dampens vibrations (BDS's vibration damper
	// component, which nothing in Helix has yet).
	DampedActor
)

// Flags are the event's flags, 0 for one no sensor hears.
func (id ID) Flags() Flags {
	switch id {
	case 0, ItemInteractStart, TendrilsClicking, Shriek:
		return 0
	case BlockDestroy, BlockPlace, ProjectileLand:
		return Heard | DampedBlock
	case EntityMove, HitGround:
		return Heard | SneakQuiet | DampedUnder
	case ItemInteractFinish, ProjectileShoot, Swim:
		return Heard | SneakQuiet
	case SculkTouch:
		return Heard | DampedActor
	}
	if id < 0 || id > Unequip {
		return 0
	}
	return Heard
}

// frequencies is BDS's frequency of IDs 1 to 64.
var frequencies = [...]int32{
	10, 10, 11, 9, 9, 12, 9, 10, 13, 2, 9, 10, 10, 8, 8, 4, 7, 15, 5, 6,
	6, 1, 14, 4, 4, 5, 15, 1, 12, 13, 2, 3, 0, 14, 6, 10, 9, 10, 10, 2,
	3, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 0, 0, 6, 3,
	2, 1, 14, 4,
}

// Frequency is the frequency a sensor reads from an event: what its comparator gives
// and what a calibrated sensor filters on.
func (id ID) Frequency() int32 {
	switch {
	case id == Unequip:
		return unequipFrequency
	case id < 1 || int(id) > len(frequencies):
		return 0
	}
	return frequencies[id-1]
}

// stepScale is how much each block moved counts, squared: three steps a block.
const stepScale = 9

// Steps counts how far something has moved, for the entity_move and swim events it makes on its
// way. The zero value is ready to use.
type Steps struct {
	last         mgl32.Vec3
	walked, next float32
	started      bool
}

// Start sets where the first move begins, if it has not begun.
func (s *Steps) Start(pos mgl32.Vec3) {
	if !s.started {
		s.last, s.next, s.started = pos, 1, true
	}
}

// Moved adds the move to pos, up and down too with vertical, and reports a step reached. It is
// not called in the air: that way counts once there is ground again.
func (s *Steps) Moved(pos mgl32.Vec3, vertical bool) bool {
	d := pos.Sub(s.last)
	if !vertical {
		d[1] = 0
	}
	s.walked += float32(math.Sqrt(float64(stepScale * d.LenSqr())))
	s.last = pos
	if s.walked < s.next {
		return false
	}
	s.next = float32(math.Floor(float64(s.walked + 1)))
	return true
}

// Falling watches for something coming down. The zero value is ready to use.
type Falling struct{ fell bool }

// Landed takes a tick's move up and whether it ended on the ground, and reports a fall ended.
func (f *Falling) Landed(up float32, onGround bool) bool {
	fell := up < 0 || f.fell && up == 0
	f.fell = fell && !onGround
	return fell && onGround
}
