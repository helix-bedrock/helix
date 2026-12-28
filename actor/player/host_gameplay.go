package player

import (
	"fmt"
	"reflect"

	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix/actor/mob/spear"
	"github.com/helix-bedrock/helix/block/spawner"
)

// freezeGameplay ends the gameplay part of the Setup and returns the gameplay of one world: what is registered is the
// same in each, but what a world changes while it runs, and who hears its events, is its own.
func (s *Setup) freezeGameplay() (*gameplay, error) {
	gs := s.h.game
	if err := gs.tables.load(); err != nil {
		return nil, err
	}
	gs.commitSystems()
	if err := gs.loadBanners(); err != nil {
		return nil, err
	}
	g := &gameplay{
		eventLists:    gs.eventLists,
		gameTables:    gs.tables,
		tuning:        gs.tuning.Fork(),
		breathable:    gs.breathable.Fork(),
		shoulderRules: gs.shoulderRules,
		sys:           gs.sys,
		itemLifetime:  gs.itemLifetime.Fork(),
		enchants:      gs.enchants.Fork(),
		enchantRules:  gs.enchantRules.Fork(),
		effects:       gs.effects.Fork(),
		potions:       gs.potions.Fork(),
		blocks:        gs.blocks.Fork(),
		banners:       gs.banners.Fork(),
		motives:       gs.motives.Fork(),
		dropRules:     gs.dropRules.Fork(),
		toGlobal:      newGlobalQueue(),
	}
	if err := g.freezeEvents(); err != nil {
		return nil, err
	}
	g.freezeCustom(gs.custom)
	return g, nil
}

// load reads the tables, the first time it is called.
func (t *gameTables) load() error {
	if t.mining != nil {
		return nil
	}
	m, err := loadMining()
	if err != nil {
		return err
	}
	bp, err := data.BreakPlaceData()
	if err != nil {
		return err
	}
	explorers, err := data.ReadExplorerMaps()
	if err != nil {
		return err
	}
	signs, err := newSignTable()
	if err != nil {
		return err
	}
	trials, err := spawner.LoadConfigs()
	if err != nil {
		return err
	}
	placement, err := data.PlacementData()
	if err != nil {
		return err
	}
	spears, err := spear.Load()
	if err != nil {
		return err
	}
	combat, err := loadCombat()
	if err != nil {
		return err
	}
	flags, err := data.AllItemFlags()
	if err != nil {
		return err
	}
	*t = gameTables{
		mining:         m,
		combat:         combat,
		kinetic:        spears.Kinetic,
		piercing:       spears.Piercing,
		swing:          spears.Swing,
		attackCooldown: spears.Cooldown,
		durability:     bp.Items,
		fireResistant:  set(flags.FireResistant),
		handEquipped:   set(flags.HandEquipped),
		replaceables:   set(bp.Replaceable),
		notReplacedBy:  map[string]map[string]bool{},
		placement:      placement,
		explorers:      explorers,
		signs:          signs,
		trials:         trials,
		blockUses:      vanillaBlockUses(),
		itemUses:       vanillaItemUses(),
	}
	for name, by := range bp.NotReplacedBy {
		t.notReplacedBy[name] = set(by)
	}
	return nil
}

// freezeEvents gives the world listeners of its own for every event, in the order they run, their Global listeners'
// copies going through the world's queue.
func (g *gameplay) freezeEvents() error {
	lists := reflect.ValueOf(&g.eventLists).Elem()
	for i := range lists.NumField() {
		f := lists.Field(i).Addr()
		// The fields are not exported, which only a pointer made anew gets around.
		l, ok := reflect.NewAt(f.Type().Elem(), f.UnsafePointer()).Interface().(eventList)
		if !ok {
			return fmt.Errorf("%s is no list of listeners", lists.Type().Field(i).Name)
		}
		g.freezeEvent(l)
	}
	return nil
}

// freezeEvent gives the world listeners of its own for one event.
func (g *gameplay) freezeEvent(l eventList) {
	if set := l.own(g.toGlobal); set != nil {
		g.events = append(g.events, set)
	}
}
