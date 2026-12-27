package mob

import (
	"slices"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/farm"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// The farmer's hooks: harvest_farm_block, fertilize_farm_block (behavior.Farmer) and
// work_composter (behavior.Composter). The goals look at the world and at the mob's
// inventory as they think; the blocks change at Apply (FarmEnv), and what the work uses up
// leaves the inventory then.

// FarmEnv is the engine's side of a farmer's work. All but Farm run at Apply.
type FarmEnv interface {
	// Farm is the world's farming, nil for none.
	Farm() *farm.Ticker
	// FallBlock breaks the block at pos with its drops.
	FallBlock(r *world.Region, pos cube.Pos, block uint32)
	// FertilizeCrop is bone meal on the crop at p; false when it grew nothing.
	FertilizeCrop(r *world.Region, p behavior.Pos) bool
	// DropBoneMeal drops the bone meal of an emptied composter at p.
	DropBoneMeal(r *world.Region, p behavior.Pos)
}

// The farm work an opFarm does at Apply.
const (
	farmHarvest = iota
	farmPlant
	farmFertilize
	farmEmpty
	farmFill
)

// farmEnv is the engine's farming, false where it has none or the mob is in no region.
func (m *Mob) farmEnv() (FarmEnv, bool) {
	e, ok := m.rt.Env.(FarmEnv)
	return e, ok && m.v.r != nil && e.Farm() != nil
}

// planted is the crop an item plants on farmland, false for an item that plants none.
func (m *Mob) planted(e FarmEnv, name string) (crop uint32, ok bool) {
	crop, ok = m.rt.Blocks.reg.Block(item.PlantedBlocks[name])
	return crop, ok && e.Farm().IsCrop(crop)
}

// Crop implements behavior.Farmer: a block of the crop tag, grown at the last growth. Crops
// with another last growth never count as grown, as in BDS.
func (m *Mob) Crop(p behavior.Pos) (grown, ok bool) {
	if m.v.r == nil {
		return false, false
	}
	b := m.v.block(p, 0)
	reg := m.rt.Blocks.reg
	if !slices.Contains(reg.Tags(b), cropTag) {
		return false, false
	}
	g, _ := reg.States(b)[statename.Growth].(int32)
	return g == cropGrowthLast+1, true
}

// HasContainer implements behavior.Farmer.
func (m *Mob) HasContainer() bool { return m.HasInventory() }

// firstSlot is the first inventory slot whose item is wanted, -1 for none.
func (m *Mob) firstSlot(wanted func(name string) bool) int32 {
	for i, it := range m.Inventory() {
		if !it.Empty() && wanted(it.Name) {
			return int32(i) //nolint:gosec // few slots
		}
	}
	return -1
}

// SeedSlot implements behavior.Farmer.
func (m *Mob) SeedSlot() int32 {
	e, ok := m.farmEnv()
	if !ok {
		return -1
	}
	return m.firstSlot(func(name string) bool { _, plants := m.planted(e, name); return plants })
}

// FertilizerSlot implements behavior.Farmer: bone meal is the only fertilizer.
func (m *Mob) FertilizerSlot() int32 {
	return m.firstSlot(func(name string) bool { return name == itemname.BoneMeal })
}

// HarvestCrop implements behavior.Farmer.
func (m *Mob) HarvestCrop(p behavior.Pos) bool {
	_, ok := m.farmEnv()
	if ok {
		m.do(op{kind: opFarm, n: farmHarvest, pos: p})
	}
	return ok
}

// PlantSeed implements behavior.Farmer: the crop comes on top of the farmland at p.
func (m *Mob) PlantSeed(slot int32, p behavior.Pos) {
	if it := m.inv.Slot(int(slot)); !it.Empty() {
		p.Y++
		m.do(op{kind: opFarm, n: farmPlant, pos: p, name: it.Name})
	}
}

// UseFertilizer implements behavior.Farmer.
func (m *Mob) UseFertilizer(slot int32, p behavior.Pos) bool {
	it := m.inv.Slot(int(slot))
	if grown, ok := m.Crop(p); it.Empty() || !ok || grown {
		return false
	}
	m.do(op{kind: opFarm, n: farmFertilize, pos: p, name: it.Name})
	return true
}

// EmptyComposter implements behavior.Composter: the bone meal lands at the mob.
func (m *Mob) EmptyComposter(p behavior.Pos) bool {
	e, ok := m.farmEnv()
	if !ok {
		return false
	}
	if level, _ := e.Farm().ComposterLevel(m.v.block(p, 0)); level != farm.ComposterFull {
		return false
	}
	m.do(op{kind: opFarm, n: farmEmpty, pos: p})
	return true
}

// FillComposter implements behavior.Composter: seeds that are no food, from the last slot on,
// of which the mob keeps minCount.
func (m *Mob) FillComposter(p behavior.Pos, most, minCount int32) bool {
	e, ok := m.farmEnv()
	if !ok {
		return false
	}
	// A composter emptied a moment ago still reads full here: it takes seeds again.
	if level, ok := e.Farm().ComposterLevel(m.v.block(p, 0)); !ok || level == farm.ComposterReady {
		return false
	}
	slots := m.Inventory()
	for _, it := range slices.Backward(slots) {
		if it.Empty() {
			continue
		}
		if _, plants := m.planted(e, it.Name); !plants || m.eatable(it) {
			continue
		}
		surplus := -minCount
		for _, o := range slots {
			if o.Name == it.Name {
				surplus += o.Count
			}
		}
		if n := min(surplus, it.Count, most); n > 0 {
			m.do(op{kind: opFarm, n: farmFill, pos: p, name: it.Name, amount: float32(n)})
			return true
		}
	}
	return false
}

// eatable reports an item with a food component.
func (m *Mob) eatable(it behavior.Item) bool {
	e, ok := m.rt.Env.(FoodEnv)
	if !ok {
		return false
	}
	_, ok = e.FoodOf(it)
	return ok
}

// useUp takes n of an item out of the inventory, from the last slot on.
func (m *Mob) useUp(name string, n int32) {
	for i := m.inv.Size() - 1; i >= 0 && n > 0; i-- {
		if it := m.inv.Slot(i); it.Name == name {
			took := min(n, it.Count)
			it.Count -= took
			n -= took
			m.inv.SetSlot(i, it)
		}
	}
}

// runFarmOp does a farmer's work at Apply. Another mob may have done it first: then nothing is
// used up.
func (m *Mob) runFarmOp(r *world.Region, o *op) {
	e, ok := m.farmEnv()
	if !ok || m.Dead() {
		return
	}
	at := cube.Pos{int(o.pos.X), int(o.pos.Y), int(o.pos.Z)}
	switch o.n {
	case farmHarvest:
		if grown, _ := m.Crop(o.pos); grown {
			e.FallBlock(r, at, m.v.block(o.pos, 0))
		}
	case farmPlant:
		if crop, ok := m.planted(e, o.name); ok && e.Farm().Plant(r, at, crop) {
			m.useUp(o.name, 1)
		}
	case farmFertilize:
		if e.FertilizeCrop(r, o.pos) {
			m.useUp(o.name, 1)
		}
	case farmEmpty:
		if e.Farm().EmptyComposter(r, at) {
			e.DropBoneMeal(r, blockOf(m.Pos()))
		}
	case farmFill:
		m.useUp(o.name, int32(e.Farm().Compost(r, at, o.name, int(o.amount)))) //nolint:gosec // at most a stack
	}
}

var (
	_ behavior.Farmer    = (*Mob)(nil)
	_ behavior.Composter = (*Mob)(nil)
)
