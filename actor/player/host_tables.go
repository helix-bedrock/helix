package player

import (
	"fmt"

	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/blockuse"
	"github.com/helix-bedrock/helix/block/commandblock"
	"github.com/helix-bedrock/helix/block/connect"
	"github.com/helix-bedrock/helix/block/copper"
	"github.com/helix-bedrock/helix/block/place"
	"github.com/helix-bedrock/helix/block/sculk"
	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/game/worldmap"
	"github.com/helix-bedrock/helix/server/registry"
)

// hostTables are the block and item tables made from the registry and the game's data. Nothing changes them once they
// are loaded, so the worlds of a server share them (Server.tables); the Host's fields of the same names say what each is.
type hostTables struct {
	connections   *connect.Table
	attach        *attach.Table
	place         *place.Table
	commandBlocks *commandblock.Table
	chests        *chestTable
	furnaces      *container.FurnaceFacts
	discs         map[string]data.MusicDisc
	drops         *loot.Table
	entityLoot    *loot.EntityTables
	sculk         *sculk.Blocks
	doubleSlabs   map[string]string
	coppers       *copper.Table
	ores          blockuse.Ores
	foods         map[string]FoodItem
	mobFoods      map[string]mob.Food
	mapPalette    *worldmap.Palette
}

// tables returns the tables for reg, loaded by the first world that asks. Runs: anywhere.
func (s *Server) tables(reg *registry.Registry) (*hostTables, error) {
	s.tablesMu.Lock()
	defer s.tablesMu.Unlock()
	if s.shared != nil {
		return s.shared, nil
	}
	t, err := loadHostTables(reg)
	if err != nil {
		return nil, err
	}
	s.shared = t
	return t, nil
}

// loadHostTables loads the tables.
func loadHostTables(reg *registry.Registry) (*hostTables, error) {
	t := &hostTables{
		sculk: sculk.NewBlocks(reg.Blocks), doubleSlabs: newDoubleSlabs(reg.Blocks), coppers: copper.NewTable(reg.Blocks),
		ores: blockuse.OresOf(reg.Blocks), foods: item.Foods(reg.Items),
		commandBlocks: commandblock.NewTable(reg.Blocks),
	}
	t.mobFoods = mobFoodTable(t.foods)
	var err error
	if t.connections, err = connect.New(reg.Blocks); err != nil {
		return nil, fmt.Errorf("player: connections: %w", err)
	}
	if t.attach, err = attach.New(reg.Blocks); err != nil {
		return nil, fmt.Errorf("player: attached blocks: %w", err)
	}
	if t.place, err = place.New(reg.Blocks, t.attach); err != nil {
		return nil, err
	}
	if t.discs, err = loadDiscs(); err != nil {
		return nil, err
	}
	if t.chests, err = newChestTable(reg.Blocks); err != nil {
		return nil, fmt.Errorf("player: chests: %w", err)
	}
	if t.drops, err = loot.New(); err != nil {
		return nil, fmt.Errorf("player: drops: %w", err)
	}
	if t.entityLoot, err = loot.NewEntityTables(); err != nil {
		return nil, fmt.Errorf("player: entity loot: %w", err)
	}
	if t.furnaces, err = container.LoadFurnaceFacts(); err != nil {
		return nil, fmt.Errorf("player: furnaces: %w", err)
	}
	if t.mapPalette, err = worldmap.LoadPalette(reg); err != nil {
		return nil, err
	}
	return t, nil
}
