package player

import (
	"maps"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// Hopper, dispenser and dropper rules from BDS 1.26.60.
const (
	// A dispensed item starts ejectReach from the block's centre towards its front,
	// ejectLow above the bottom of the block when it faces a side.
	ejectReach = 0.7
	// transferCooldownTag is the saved hopper cooldown.
	transferCooldownTag = "TransferCooldown"
)

// machineSpec is what makes each of these block entities differ.
type machineSpec struct {
	id     string
	size   int
	window byte
	hopper bool
	// dropper pushes into a container in front of it.
	dropper bool
	// crafter makes recipes instead of giving out what it holds.
	crafter bool
	// furnace smelts: a furnace, blast furnace or smoker, lit or not.
	furnace *container.FurnaceKind
	// brewing brews potions: a brewing stand.
	brewing bool
	// barrel shows open_bit while anyone has it open.
	barrel bool
}

// machineSpecs are the blocks that have only slots.
var machineSpecs = map[string]*machineSpec{
	blockname.Hopper:          {id: "Hopper", size: 5, window: byte(protocol.ContainerTypeHopper), hopper: true},
	blockname.Dispenser:       {id: "Dispenser", size: 9, window: byte(protocol.ContainerTypeDispenser)},
	blockname.Dropper:         {id: "Dropper", size: 9, window: byte(protocol.ContainerTypeDropper), dropper: true},
	blockname.Crafter:         {id: nbtkey.BlockEntityCrafter, size: crafterSize, window: byte(protocol.ContainerTypeCrafter), crafter: true},
	blockname.Furnace:         furnaceSpec,
	blockname.LitFurnace:      furnaceSpec,
	blockname.BlastFurnace:    blastFurnaceSpec,
	blockname.LitBlastFurnace: blastFurnaceSpec,
	blockname.Smoker:          smokerSpec,
	blockname.LitSmoker:       smokerSpec,
	blockname.BrewingStand:    brewingStandSpec,
	blockname.Barrel:          {id: nbtkey.BlockEntityBarrel, size: barrelSize, window: byte(protocol.ContainerTypeContainer), barrel: true},
}

// machineByID is the spec of a saved id, nil if it is no such block.
func machineByID(id string) *machineSpec {
	for _, spec := range machineSpecs {
		if spec.id == id {
			return spec
		}
	}
	return nil
}

// loadMachine brings back a saved hopper, dispenser or dropper.
func (s *Host) loadMachine(pos cube.Pos, saved map[string]any, spec *machineSpec) *Chest {
	c := s.newMachine(pos, spec)
	c.saved = maps.Clone(saved)
	if c.furnace != nil {
		c.furnace.Load(c.saved)
	}
	for _, item := range item.Compounds(saved[nbtkey.Items]) {
		slot, _ := item[nbtkey.Slot].(uint8)
		if int(slot) < spec.size {
			c.items[slot] = s.loadedItem(item)
		}
	}
	c.cooldown, _ = saved[transferCooldownTag].(int32)
	if v, ok := saved[disabledSlotsTag].(int16); ok {
		c.disabled = uint16(v) & allCrafterSlots //nolint:gosec // masked
	}
	if c.brewing != nil {
		c.brewing.load(saved)
	}
	dropReadTags(c.saved, disabledSlotsTag, nbtkey.Items, transferCooldownTag)
	return c
}

// halfSize is how many slots this block entity itself has.
func (c *Chest) halfSize() int {
	if c.machine != nil {
		return c.machine.size
	}
	return chestSize
}

// windowType is the kind of window the client opens for it.
func (c *Chest) windowType() byte {
	if c.machine != nil {
		return c.machine.window
	}
	return byte(protocol.ContainerTypeContainer)
}

// frontOf is the block a hopper or dispenser faces. A hopper has no up.
func (s *Host) frontOf(block uint32, pos cube.Pos) (cube.Face, cube.Pos) {
	f := cube.FaceDown
	if v, ok := s.reg.Blocks.States(block)[statename.FacingDirection].(int32); ok && v >= int32(cube.FaceDown) && v <= int32(cube.FaceEast) {
		f = cube.Face(v)
	}
	return f, pos.Side(f)
}

// CircuitHooks are the blocks redstone answers for. Any may be nil.
type CircuitHooks struct {
	// ArmAlone says whether the block at pos is a piston's arm with no piston behind it.
	ArmAlone func(r *world.Region, pos cube.Pos, block uint32) bool
	// Use is a player using a block; false if it does nothing.
	Use func(r *world.Region, pos cube.Pos, block uint32) bool
	// Attack is a player starting to break a block.
	Attack func(r *world.Region, pos cube.Pos, block uint32)
	// Destroy is a player about to break a block with the item called item in hand.
	Destroy func(r *world.Region, pos cube.Pos, block uint32, item string)
	// ChestViewers says how many have the trapped chest at pos open.
	ChestViewers func(r *world.Region, pos cube.Pos, n int32)
	// ShulkerOpen is a player opening (open) or closing the shulker box at pos, each time
	// one does, which takes the box out of the circuit while it is open, as in BDS.
	ShulkerOpen func(r *world.Region, pos cube.Pos, open bool)
	// RingBell is a player with this yaw clicking the bell at pos, false if that does not
	// ring it.
	RingBell func(r *world.Region, pos cube.Pos, block uint32, yaw float32) bool
	// WindBell is a wind burst reaching the bell at pos, false if that does not ring it.
	WindBell func(r *world.Region, pos cube.Pos, block uint32) bool
	// HitBell is a projectile hitting the bell at pos, false if the block is not a bell.
	HitBell func(r *world.Region, pos cube.Pos, block uint32) bool
	// SwingBell rings the bell at pos the way dir (0 to 3), false if the block is not a bell.
	SwingBell func(r *world.Region, pos cube.Pos, block uint32, dir int32) bool
	// JukeboxPower gives the jukebox at pos this power.
	JukeboxPower func(r *world.Region, pos cube.Pos, power int32)
	// HitTarget is a projectile landing at hit on the target block at pos: the power it
	// gives, 0 if the block is not a target. arrow says it was an arrow or trident.
	HitTarget func(r *world.Region, pos cube.Pos, hit mgl32.Vec3, arrow bool) int32
	// StrikeRod is lightning striking the lightning rod at pos, false if it is no rod.
	StrikeRod func(r *world.Region, pos cube.Pos) bool
	// PulseLectern is a page turned on the lectern at pos, false if it is no lectern.
	PulseLectern func(r *world.Region, pos cube.Pos) bool
	// ActivateSculk turns the sculk sensor at pos on with power, false if it is no sensor or
	// is already on.
	ActivateSculk func(r *world.Region, pos cube.Pos, power int32) bool
	// SculkInput is the power going into the calibrated sculk sensor at pos from behind.
	SculkInput func(r *world.Region, pos cube.Pos) int32
	// CartOnRail is a minecart in the block at pos.
	CartOnRail func(r *world.Region, pos cube.Pos)
	// Signal is the strength of the circuit part at pos, -1 for none: what an armour
	// stand takes its pose from.
	Signal func(r *world.Region, pos cube.Pos) int32
	// RedstoneTick reports whether this is the tick after r's circuits evaluated, the only
	// tick BDS's hoppers act on. Nil means every tick.
	RedstoneTick func(r *world.Region) bool
	// IsComponent reports whether a block state is one redstone deals with, for the
	// redstone debug view. Nil means none is.
	IsComponent func(block uint32) bool
	// Links calls in for each circuit part feeding the one at pos and out for each it
	// feeds, false when pos has none (circuit.Ticker.Links), for the redstone debug view.
	// Nil means no links are shown.
	Links func(r *world.Region, pos cube.Pos, in, out circuit.LinkFn) bool
	// Changes gives the circuit parts of r that changed in its last evaluation, in order,
	// with a count of the evaluations recorded and the region tick of that one
	// (circuit.Ticker.Changes), for the redstone ticks debug view. Nil means none is shown.
	Changes func(r *world.Region) (changes []circuit.PartChange, round uint64, tick int64)
}

// SetCircuitHooks sets what redstone answers for. Call it before any player joins.
func (s *Host) SetCircuitHooks(h CircuitHooks) { s.circuits = h }

// shulkerCircuit tells the circuit a player opened (open) or closed a shulker box. BDS does
// it for every player, not only the first to open or the last to close: the first of two
// viewers to close puts the box back while the lid is still up.
func (c *Chest) shulkerCircuit(r *world.Region, open bool) {
	if report := c.s.circuits.ShulkerOpen; report != nil && c.shulker && c.cart == nil && c.boat == nil {
		report(r, c.pos, open)
	}
}

// viewersChanged tells a trapped chest, both halves of a double one, who has it open.
func (c *Chest) viewersChanged(r *world.Region) {
	report := c.s.circuits.ChestViewers
	if report == nil || c.cart != nil {
		return
	}
	b, ok := r.Block(c.pos, 0)
	if !ok || c.s.chests.kind[b] != chestTrapped {
		return
	}
	lead, follower := c.halves(r)
	n := int32(len(lead.viewers)) + lead.mobViewers //nolint:gosec // few players
	report(r, lead.pos, n)
	if follower != nil {
		report(r, follower.pos, n)
	}
}

// HitTarget is a projectile landing at hit on the target block at pos, for whatever makes
// projectiles: the power the target gives, 0 if the block is not one. Runs: owner of the region.
func (s *Host) HitTarget(r *world.Region, pos cube.Pos, hit mgl32.Vec3, arrow bool) int32 {
	if fn := s.circuits.HitTarget; fn != nil {
		return fn(r, pos, hit, arrow)
	}
	return 0
}
