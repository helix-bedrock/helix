package player

import (
	"maps"
	"slices"

	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix/block/blockuse"
	"github.com/helix-bedrock/helix/block/commandblock"
	"github.com/helix-bedrock/helix/block/sign"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/game/vibration"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/hx"
	"github.com/helix-bedrock/world/nbtkey"
)

// chestTable holds the chest facts of every block state. It does not change after
// it is built, so any region may read it.
type chestTable struct {
	kind []int8
	// dir is the direction a chest state faces.
	dir []direction.Cardinal
	// clear marks the states that never stop a chest under them opening.
	clear []bool
}

// newChestTable builds the table from BDS's chest obstruction data.
func newChestTable(blocks *registry.Blocks) (*chestTable, error) {
	obstruction, err := data.ChestObstructionData()
	if err != nil {
		return nil, err
	}
	whole := make(map[string]bool, len(obstruction.Blocks))
	for _, name := range obstruction.Blocks {
		whole[name] = true
	}
	n := blocks.BlockCount()
	t := &chestTable{kind: make([]int8, n), dir: make([]direction.Cardinal, n), clear: make([]bool, n)}
	for id := range n {
		state := uint32(id) //nolint:gosec // state IDs fit uint32
		name, states := blocks.Name(state), blocks.States(state)
		t.kind[id] = chestKindOf(name)
		if dir, ok := states[cardinalState].(string); ok {
			// A value BDS does not have counts as south, its first.
			t.dir[id], _ = direction.Parse(dir)
		}
		t.clear[id] = whole[name] || slices.ContainsFunc(obstruction.States[name], func(listed map[string]any) bool {
			return sameStates(listed, states)
		})
	}
	return t, nil
}

// chestKindOf is the kind of chest a block is.
func chestKindOf(name string) int8 {
	switch {
	case name == blockname.Chest:
		return chestPlain
	case name == blockname.TrappedChest:
		return chestTrapped
	case blockfamily.CopperChest.Has(name):
		return chestCopper
	case name == blockname.EnderChest:
		return chestEnder
	case machineSpecs[name] != nil:
		return chestMachine
	case item.ShulkerBox(name):
		return chestShulker
	}
	return chestNone
}

// sameStates reports whether states read from JSON, where numbers are floats, are
// the block's.
func sameStates(listed, states map[string]any) bool {
	if len(listed) != len(states) {
		return false
	}
	for k, want := range listed {
		got, ok := states[k]
		if !ok {
			return false
		}
		f, isNum := want.(float64)
		switch v := got.(type) {
		case uint8:
			if !isNum || float64(v) != f {
				return false
			}
		case int32:
			if !isNum || float64(v) != f {
				return false
			}
		default:
			if got != want {
				return false
			}
		}
	}
	return true
}

// chestEntities is the world's list of block entities the engine runs.
type chestEntities struct {
	s *Host
}

// New returns a new block entity for the block, nil for a block without one.
func (e chestEntities) New(block uint32) world.BlockEntity {
	name := e.s.reg.Blocks.Name(block)
	if blockfamily.CopperGolemStatue.Has(name) {
		return &GolemStatue{s: e.s}
	}
	switch name {
	case blockname.Jukebox:
		return &jukeboxEntity{s: e.s}
	case blockname.ChiseledBookshelf:
		return &Bookshelf{s: e.s}
	case blockname.Lectern:
		return &Lectern{s: e.s}
	case blockname.Beacon:
		return &Beacon{s: e.s}
	case blockname.Conduit:
		return &Conduit{s: e.s, target: conduitNoTarget}
	case blockname.EndGateway:
		return &EndGateway{s: e.s}
	case blockname.CreakingHeart:
		return e.s.newCreakingHeart()
	case blockname.Cauldron:
		return e.s.newCauldron()
	case blockname.FlowerPot:
		return &FlowerPot{s: e.s}
	case blockname.StructureBlock:
		return e.s.newStructureBlock()
	case blockname.CommandBlock, blockname.RepeatingCommandBlock, blockname.ChainCommandBlock:
		return e.s.commandBlocks.New()
	case blockname.DecoratedPot:
		return e.s.newDecoratedPot()
	case blockname.SculkSensor, blockname.CalibratedSculkSensor:
		return e.s.newSculkSensor(name == blockname.CalibratedSculkSensor)
	case blockname.SculkShrieker:
		return &SculkShrieker{s: e.s, l: vibration.Listener{Range: shriekerRange}}
	case blockname.SculkCatalyst:
		return e.s.newSculkCatalyst()
	case blockname.EnchantingTable:
		return &enchantTableEntity{}
	case blockname.MobSpawner:
		return e.s.newSpawner()
	case blockname.TrialSpawner:
		return e.s.newTrialSpawner()
	case blockname.Vault:
		return e.s.newVault()
	case blockuse.Bed:
		return newBedEntity()
	}
	if name == blockname.Lodestone {
		return &lodestoneEntity{s: e.s, handle: trackInvalid}
	}
	if kind, ok := skullTypes[name]; ok {
		return &skullEntity{s: e.s, skullType: kind}
	}
	switch {
	case isCampfireName(name):
		return &Campfire{s: e.s}
	case isHiveName(name):
		return &Beehive{s: e.s, spawnBees: true}
	case blockfamily.Shelf.Has(name):
		return &Shelf{s: e.s}
	case isBrushable(name):
		return e.s.newBrushable()
	case isBannerBlock(name):
		return &bannerEntity{}
	case isFrameBlock(name):
		return e.s.newFrame(name == blockname.GlowFrame)
	case sign.IsBlock(name):
		return &signEntity{Entity: sign.New(blockfamily.HangingSign.Has(name))}
	}
	t := e.s.chests
	if int(block) >= len(t.kind) || t.kind[block] == chestNone {
		return nil
	}
	if spec := machineSpecs[name]; spec != nil {
		return e.s.newMachine(cube.Pos{}, spec)
	}
	return &Chest{s: e.s, lead: true, ender: t.kind[block] == chestEnder, shulker: t.kind[block] == chestShulker, facing: shulkerDefaultFacing}
}

// Load brings back a saved block entity by its id; a chest as BDS loads one. A follower
// waits for its lead's tick to link them; only the lead reads the partner's position.
func (e chestEntities) Load(pos cube.Pos, saved map[string]any) (world.BlockEntity, bool) {
	id, _ := saved[nbtkey.ID].(string)
	switch id {
	case nbtkey.BlockEntityJukebox:
		return e.s.loadJukebox(saved), true
	case nbtkey.BlockEntityBed:
		return loadBed(saved), true
	case blockEntityLodestone:
		return e.s.loadLodestone(saved), true
	case nbtkey.BlockEntitySkull:
		return e.s.loadSkull(saved), true
	case nbtkey.BlockEntityMobSpawner:
		return e.s.loadSpawner(saved), true
	case nbtkey.BlockEntityTrialSpawner:
		return e.s.loadTrialSpawner(saved), true
	case nbtkey.BlockEntityVault:
		return e.s.loadVault(saved), true
	case nbtkey.BlockEntityCampfire:
		return e.s.loadCampfire(saved), true
	case nbtkey.BlockEntityBeehive:
		return e.s.loadBeehive(saved), true
	case nbtkey.BlockEntityShelf:
		return e.s.loadShelf(saved), true
	case nbtkey.BlockEntityChiseledBookshelf:
		return e.s.loadBookshelf(saved), true
	case nbtkey.BlockEntityLectern:
		return e.s.loadLectern(saved), true
	case nbtkey.BlockEntityBeacon:
		return e.s.loadBeacon(saved), true
	case nbtkey.BlockEntityConduit:
		return e.s.loadConduit(saved), true
	case nbtkey.BlockEntityEndGateway:
		return e.s.loadEndGateway(saved), true
	case nbtkey.BlockEntityCreakingHeart:
		return e.s.loadCreakingHeart(saved), true
	case nbtkey.BlockEntityCauldron:
		return e.s.loadCauldron(saved), true
	case nbtkey.BlockEntityFlowerPot:
		return e.s.loadFlowerPot(saved), true
	case nbtkey.BlockEntityStructureBlock:
		return e.s.loadStructureBlock(saved), true
	case commandblock.EntityID:
		return e.s.commandBlocks.Load(saved), true
	case nbtkey.BlockEntityCopperGolemStatue:
		return e.s.loadGolemStatue(saved), true
	case nbtkey.BlockEntityDecoratedPot:
		return e.s.loadDecoratedPot(saved), true
	case nbtkey.BlockEntityBrushableBlock:
		return e.s.loadBrushable(saved), true
	case nbtkey.BlockEntitySculkSensor, nbtkey.BlockEntityCalibratedSculkSensor:
		return e.s.loadSculkSensor(saved, id == nbtkey.BlockEntityCalibratedSculkSensor), true
	case nbtkey.BlockEntitySculkShrieker:
		return e.s.loadShrieker(saved), true
	case blockEntitySculkCatalyst:
		return e.s.loadSculkCatalyst(saved), true
	case nbtkey.BlockEntityBanner:
		return e.s.loadBanner(saved), true
	case nbtkey.BlockEntityItemFrame, nbtkey.BlockEntityGlowItemFrame:
		return e.s.loadFrame(saved, id == nbtkey.BlockEntityGlowItemFrame), true
	case nbtkey.BlockEntitySign, nbtkey.BlockEntityHangingSign:
		return &signEntity{Entity: sign.LoadEntity(saved)}, true
	case nbtkey.BlockEntityEnchantTable:
		return &enchantTableEntity{saved: maps.Clone(saved)}, true
	}
	if spec := machineByID(id); spec != nil {
		return e.s.loadMachine(pos, saved, spec), true
	}
	if id != nbtkey.BlockEntityChest && id != nbtkey.BlockEntityEnderChest && id != nbtkey.BlockEntityShulkerBox {
		return nil, false
	}
	c := &Chest{s: e.s, pos: pos, lead: true, ender: id == nbtkey.BlockEntityEnderChest, shulker: id == nbtkey.BlockEntityShulkerBox, saved: maps.Clone(saved)}
	c.facing, _ = saved[shulkerFacingTag].(uint8)
	for _, item := range item.Compounds(saved[nbtkey.Items]) {
		slot, _ := item[nbtkey.Slot].(uint8)
		if int(slot) < chestSize {
			c.items[slot] = e.s.loadedItem(item)
		}
	}
	if v, ok := saved[nbtkey.PairLead].(uint8); ok {
		c.lead = v != 0
	}
	x, okX := saved[nbtkey.PairX].(int32)
	z, okZ := saved[nbtkey.PairZ].(int32)
	if okX && okZ && c.lead {
		c.pending, c.partner = true, cube.Pos{int(x), pos[1], int(z)}
	}
	if _, ok := saved[nbtkey.ForceUnpair]; ok {
		c.lead, c.paired = true, false
	}
	findable, _ := saved[nbtkey.Findable].(uint8)
	c.findable = findable != 0
	if ref, ok := saved[hx.ItemsRefTag].(map[string]any); ok && c.shulker {
		if h := item.ContentsFromRef(ref); h != nil {
			c.holdFrom(h)
		}
	}
	dropReadTags(c.saved, nbtkey.Items, nbtkey.Findable, nbtkey.PairLead, nbtkey.PairX, nbtkey.PairZ, nbtkey.ForceUnpair, hx.ItemsRefTag)
	return c, true
}

// nextStackID numbers an item stack for the network.
func (s *Host) nextStackID() int32 { return s.stackIDs.Next() }

// NetworkData is what the client gets of a chest: where it is and its partner.
func (c *Chest) NetworkData(pos cube.Pos) map[string]any {
	m := map[string]any{nbtkey.IsMovable: uint8(1)}
	for _, k := range [...]string{nbtkey.IsMovable, nbtkey.CustomName} {
		if v, ok := c.saved[k]; ok {
			m[k] = v
		}
	}
	m[nbtkey.ID] = nbtkey.BlockEntityChest
	if c.ender {
		m[nbtkey.ID] = nbtkey.BlockEntityEnderChest
	}
	if c.shulker {
		m[nbtkey.ID], m[shulkerFacingTag] = nbtkey.BlockEntityShulkerBox, c.facing
	}
	if c.machine != nil {
		m[nbtkey.ID] = c.machine.id
		if c.machine.crafter {
			c.crafter.Save(m)
		}
	}
	m[nbtkey.X], m[nbtkey.Y], m[nbtkey.Z] = int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
	switch {
	case c.paired || c.pending:
		m[nbtkey.PairLead] = nbtnum.Bool(c.lead)
		m[nbtkey.PairX], m[nbtkey.PairZ] = int32(c.partner[0]), int32(c.partner[2]) //nolint:gosec // block coordinates fit int32
	case c.unpaired:
		m[nbtkey.ForceUnpair] = uint8(1)
	}
	return m
}

// SaveData is what BDS saves of a chest: the same plus the items.
func (c *Chest) SaveData(pos cube.Pos) map[string]any {
	if c.boxHeld != nil {
		return c.heldSaveData(pos)
	}
	c.Warm(pos)
	m := maps.Clone(c.saved)
	if m == nil {
		m = map[string]any{}
	}
	maps.Copy(m, c.NetworkData(pos))
	items := []any{}
	for i, s := range c.items {
		if !s.Empty() {
			items = append(items, s.NBT(i, true))
		}
	}
	m[nbtkey.Items], m[nbtkey.Findable] = items, nbtnum.Bool(c.findable)
	if c.machine != nil {
		delete(m, nbtkey.Findable)
		if c.machine.hopper {
			c.hopper.Save(m)
		}
		if c.furnace != nil {
			c.furnace.Save(m)
		}
		if c.brewing != nil {
			c.brewing.Save(m)
		}
	}
	return m
}

// cardinalState is the block state a chest faces by.
const cardinalState = direction.CardinalState
