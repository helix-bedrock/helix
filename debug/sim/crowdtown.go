package sim

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/helix/world/generator"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

const (
	// townSide is the side of the town's floor in blocks, townSky how much air is above it.
	townSide = 96
	townSky  = 24
	// plotCell is how far apart the town's plots are and plotRow how many are in a row.
	plotCell = 11
	plotRow  = 8
	// fieldSide is the side of a farm's field.
	fieldSide = 5
	// portalWidth and portalHeight are the inside of the town's portals.
	portalWidth  = 2
	portalHeight = 3
	// tableAside is how far beside a crafter's chest its table stands, furnaceAside its furnace,
	// and lightAhead how far in front of it a glowstone lights the plot from below.
	tableAside   = 2
	furnaceAside = 4
	lightAhead   = 4
	// chestLogs is how many stacks of logs a crafter's chest is given, and cowsPerFarm how many
	// cows each farm.
	chestLogs   = 13
	cowsPerFarm = 3
	// furnaceFuelSlot is the slot of a furnace that burns.
	furnaceFuelSlot = 1
	// crowdNight is the time of day each step starts at, just before monsters come out.
	crowdNight = 13000
)

// plotKind is what stands on a plot of the town.
type plotKind int

// The kinds of plots, in the order they are laid out.
const (
	plotCraft plotKind = iota
	plotFarm
	plotMachine
	plotPortal
	plotKinds
)

// plotCounts is how many plots of each kind there are. More players than plots share them, as
// they do in a busy town.
func plotCounts() [plotKinds]int {
	return [plotKinds]int{plotCraft: 24, plotFarm: 20, plotMachine: 16, plotPortal: 4}
}

// town is the crowd's town: a flat floor around 0, 0 with plots on it.
type town struct {
	// floor is the Y of the air just above the floor.
	floor int
}

// middle is the middle of the town.
func (t town) middle() mgl32.Vec3 { return mgl32.Vec3{0.5, float32(t.floor), 0.5} }

// plot is the corner of the nth plot of a kind, counted round and round.
func (t town) plot(kind plotKind, nth int) cube.Pos {
	counts, first := plotCounts(), 0
	for k := range kind {
		first += counts[k]
	}
	p := first + nth%counts[kind]
	return cube.Pos{p%plotRow*plotCell - townSide/2 + plotCell/2, t.floor, p/plotRow*plotCell - townSide/2 + plotCell/2}
}

// Where the blocks of a crafter's plot stand, from its chest: a furnace fed from a chest by a
// hopper, so items move by themselves too.
var (
	craftTable   = cube.Pos{tableAside, 0, 0}
	craftFurnace = cube.Pos{furnaceAside, 0, 0}
	craftHopper  = craftFurnace.Add(cube.Pos{0, 1, 0})
	craftFeed    = craftHopper.Add(cube.Pos{0, 1, 0})
	craftLight   = cube.Pos{0, -1, lightAhead}
)

// townBlock is a block of the town and where it stands.
type townBlock struct {
	at    cube.Pos
	state uint32
}

// crafts are the blocks of every crafter's plot, in the order they are placed.
func (t town) crafts(b *registry.Blocks) ([]townBlock, error) {
	layout := []struct {
		at   cube.Pos
		name string
	}{
		{cube.Pos{}, blockname.Chest}, {craftTable, blockname.CraftingTable}, {craftFurnace, blockname.Furnace},
		{craftFeed, blockname.Chest}, {craftHopper, blockname.Hopper}, {craftLight, blockname.Glowstone},
	}
	n := plotCounts()[plotCraft]
	out := make([]townBlock, 0, n*len(layout))
	for i := range n {
		p := t.plot(plotCraft, i)
		for _, l := range layout {
			s, ok := b.Block(l.name)
			if !ok {
				return nil, fmt.Errorf("sim: the town needs the block %q", l.name)
			}
			out = append(out, townBlock{p.Add(l.at), s})
		}
	}
	return out, nil
}

// placeCrafts puts every crafter's plot up as it was built, over whatever stands there now.
func (w *World) placeCrafts(ctx context.Context, t town) error {
	crafts, err := t.crafts(w.Server.Registry().Blocks)
	if err != nil {
		return err
	}
	failed := 0
	err = w.Do(ctx, mcdb.ChunkPos{0, 0}, func(r *world.Region) {
		for _, c := range crafts {
			failed += place(r, c.at, c.state)
		}
	})
	if err == nil && failed > 0 {
		err = fmt.Errorf("sim: %d blocks of the crafters' plots could not be placed", failed)
	}
	return err
}

// blockMiddle is the middle of a block's bottom.
func blockMiddle(p cube.Pos) mgl32.Vec3 {
	return mgl32.Vec3{float32(p[0]) + 0.5, float32(p[1]), float32(p[2]) + 0.5}
}

// buildTown levels the ground and builds every plot.
func (w *World) buildTown(ctx context.Context, t town) error {
	b := w.Server.Registry().Blocks
	missing := ""
	state := func(name string) uint32 {
		s, ok := b.Block(name)
		if !ok {
			missing = name
		}
		return s
	}
	floor, dirt, soil, wheat, obsidian := state(blockname.StoneBricks), state(blockname.Dirt), state(blockname.Farmland), state(blockname.Wheat), state(blockname.Obsidian)
	water, lever, wire := state(blockname.Water), state(blockname.Lever), state(blockname.RedstoneWire)
	portal, ok := withState(b, blockname.Portal, statename.PortalAxis, "x")
	clock, err := clockStates(b)
	if missing != "" || !ok || err != nil {
		return fmt.Errorf("sim: the town needs the block %q: %w", missing, err)
	}
	failed := 0
	set := func(r *world.Region, p cube.Pos, s uint32) { failed += place(r, p, s) }
	half := townSide / 2
	// The area's ticket keeps the town in one region, so one call builds it.
	err = w.Do(ctx, mcdb.ChunkPos{0, 0}, func(r *world.Region) {
		for x := -half; x < half; x++ {
			for z := -half; z < half; z++ {
				for y := range townSky {
					r.SetBlock(cube.Pos{x, t.floor + y, z}, 0, b.Air())
				}
				r.SetBlock(cube.Pos{x, t.floor - 1, z}, 0, floor)
				r.SetBlock(cube.Pos{x, t.floor - 2, z}, 0, dirt)
			}
		}
		counts := plotCounts()
		for n := range counts[plotFarm] {
			p := t.plot(plotFarm, n)
			for i := range fieldSide * fieldSide {
				at := p.Add(cube.Pos{i % fieldSide, -1, i / fieldSide})
				if i == fieldSide*fieldSide/2 {
					set(r, at, water)
					continue
				}
				set(r, at, soil)
				set(r, at.Add(cube.Pos{0, 1, 0}), wheat)
			}
		}
		for n := range counts[plotMachine] {
			p := t.plot(plotMachine, n)
			set(r, p, lever)
			for d := 1; d <= clockDust/2; d++ {
				set(r, p.Add(cube.Pos{-1, 0, d}), wire)
			}
		}
		for n := range counts[plotPortal] {
			buildPortal(r, t.plot(plotPortal, n), obsidian, portal, set)
		}
	})
	if err != nil {
		return err
	}
	if err := w.placeCrafts(ctx, t); err != nil {
		return err
	}
	err = w.placeMachines(ctx, t, clock, set)
	if err == nil && failed > 0 {
		err = fmt.Errorf("sim: %d blocks of the town could not be placed", failed)
	}
	return err
}

// placeMachines puts a clock on each machine plot, its second half a tick later (startClocks).
func (w *World) placeMachines(ctx context.Context, t town, clock clockBlocks, set func(*world.Region, cube.Pos, uint32)) error {
	at := func(n int) cube.Pos { return t.plot(plotMachine, n).Add(cube.Pos{4, 0, 6}) }
	n := plotCounts()[plotMachine]
	err := w.Do(ctx, mcdb.ChunkPos{0, 0}, func(r *world.Region) {
		for i := range n {
			set(r, at(i).Add(cube.Pos{1, 0, 0}), clock.west)
			for d := 1; d <= clockDust/2; d++ {
				set(r, at(i).Add(cube.Pos{-d, 0, 0}), clock.dust)
			}
		}
	})
	if err != nil {
		return err
	}
	return w.Do(ctx, mcdb.ChunkPos{0, 0}, func(r *world.Region) {
		for i := range n {
			set(r, at(i), clock.east)
		}
	})
}

// buildPortal builds a lit portal whose frame's corner is at p.
func buildPortal(r *world.Region, p cube.Pos, frame, portal uint32, set func(*world.Region, cube.Pos, uint32)) {
	for pass, block := range []uint32{frame, portal} {
		for x := range portalWidth + 2 {
			for y := range portalHeight + 2 {
				inside := x > 0 && x <= portalWidth && y > 0 && y <= portalHeight
				if inside == (pass == 1) {
					set(r, p.Add(cube.Pos{x, y, 0}), block)
				}
			}
		}
	}
}

// deed is something players do that the crowd scenario counts.
type deed int

// The deeds.
const (
	deedWalk deed = iota // a block walked, counted by the bots
	deedBreak
	deedPlace
	deedUse
	deedKill
	deedCraft
	deedMove     // an item a player moved in a container
	deedTransfer // an item a hopper moved
	deedSmelt
	deedBreed
	deedDie
	deedRespawn
	deedPortal
	deedJoin
	deedPickup
	deedCount
)

// String is the deed's name in reports.
func (d deed) String() string {
	return deedNames[d]
}

// deedNames are the deeds' names in reports, by deed.
var deedNames = [deedCount]string{
	"walked", "broken", "placed", "used", "kills", "crafts", "itemsMoved", "hopperMoves", "smelted", "bred", "deaths",
	"respawns", "portals", "joins", "pickups",
}

// deeds counts what really happened, told by the server's own events.
type deeds struct {
	helix.Plugin
	n [deedCount]atomic.Int64
	// back is called with the name of a player who respawns, once set.
	back atomic.Pointer[func(name string)]
}

// deedsPlugin is the name of the plugin that counts the deeds.
const deedsPlugin = "CrowdDeeds"

// Info names the plugin.
func (*deeds) Info() helix.Info {
	return helix.Info{Name: deedsPlugin, Description: "Counts what the players of a load test do."}
}

// counts is an event handler that counts d.
func counts[E any](n *[deedCount]atomic.Int64, d deed) func(E) { return func(E) { n[d].Add(1) } }

// Setup listens to everything counted.
func (p *deeds) Setup(s *helix.Setup) error {
	ps, last := s.Player, player.Monitor
	for _, err := range []error{
		player.OnBlockBreak(ps, counts[*player.BlockBreakEvent](&p.n, deedBreak), last),
		player.OnBlockPlace(ps, counts[*player.BlockPlaceEvent](&p.n, deedPlace), last),
		player.OnBlockUse(ps, counts[*player.BlockUseEvent](&p.n, deedUse), last),
		player.OnCraft(ps, counts[*player.CraftEvent](&p.n, deedCraft), last),
		player.OnContainerItem(ps, counts[*player.ContainerItemEvent](&p.n, deedMove), last),
		player.OnContainerTransfer(ps, counts[*player.ContainerTransferEvent](&p.n, deedTransfer), last),
		player.OnFurnaceSmelt(ps, counts[*player.FurnaceSmeltEvent](&p.n, deedSmelt), last),
		player.OnBreed(ps, counts[*player.BreedEvent](&p.n, deedBreed), last),
		player.OnDeath(ps, counts[*player.DeathEvent](&p.n, deedDie), last),
		player.OnDimensionChange(ps, counts[*player.DimensionChangeEvent](&p.n, deedPortal), last),
		player.OnJoin(ps, counts[*player.JoinEvent](&p.n, deedJoin), last),
		player.OnItemPickup(ps, counts[*player.ItemPickupEvent](&p.n, deedPickup), last),
		player.OnMobDeath(ps, func(e *player.MobDeathEvent) {
			if e.Killer != nil {
				p.n[deedKill].Add(1)
			}
		}, last),
		player.OnRespawn(ps, func(e *player.RespawnEvent) {
			p.n[deedRespawn].Add(1)
			if back := p.back.Load(); back != nil {
				(*back)(e.Player.Name())
			}
		}, last),
	} {
		if err != nil {
			return err
		}
	}
	return nil
}

// counted is the count of every deed now.
func (p *deeds) counted() (out [deedCount]int64) {
	for d := range out {
		out[d] = p.n[d].Load()
	}
	return out
}

// crowdHost is the server's side of the crowd scenario: the town and who plays what.
type crowdHost struct {
	w     *World
	town  town
	roles []crowdRole
	seats []seat
	deeds *deeds
}

// crowdConfig is conf as the crowd's server runs: vanilla survival terrain with mobs.
func crowdConfig(conf Config, d *deeds) Config {
	conf.WorldType, conf.MobSpawning = generator.NameVanilla, true
	conf.Plugins = append(conf.Plugins, d)
	return conf
}

// command runs console commands, an error for the first refused.
func (h *crowdHost) command(lines ...string) error {
	for _, l := range lines {
		if out := h.w.Host.RunConsoleAndWait(l); out.Failed() {
			return fmt.Errorf("sim: %s: %v", l, out.Messages())
		}
	}
	return nil
}

// prepare builds the town and sets the world's rules.
func (h *crowdHost) prepare(ctx context.Context) error {
	if err := h.w.buildTown(ctx, h.town); err != nil {
		return err
	}
	return h.command("/difficulty normal", "/gamerule sendcommandfeedback false", "/gamerule showdeathmessages false",
		fmt.Sprintf("/setworldspawn 0 %d 0", h.town.floor))
}

// refill makes a step start as the last one did: night, the crafters' plots standing again
// (creepers and players of the last step may have blown or broken them), full chests, fuelled
// furnaces, cows.
func (h *crowdHost) refill(ctx context.Context) error {
	if err := h.w.placeCrafts(ctx, h.town); err != nil {
		return err
	}
	lines := []string{fmt.Sprintf("/time set %d", crowdNight)}
	n := plotCounts()
	for i := range n[plotCraft] {
		p := h.town.plot(plotCraft, i)
		for slot := range chestLogs {
			for _, at := range []cube.Pos{p, p.Add(craftFeed)} {
				lines = append(lines, fmt.Sprintf("/replaceitem block %d %d %d slot.container %d %s %d", at[0], at[1], at[2], slot, blockname.OakLog, stackFull))
			}
		}
		fuel := p.Add(craftFurnace)
		lines = append(lines, fmt.Sprintf("/replaceitem block %d %d %d slot.container %d %s %d", fuel[0], fuel[1], fuel[2], furnaceFuelSlot, itemname.Coal, stackFull))
	}
	if err := h.command(lines...); err != nil {
		return err
	}
	for i := range n[plotFarm] * cowsPerFarm {
		at := h.town.plot(plotFarm, i).Add(cube.Pos{fieldSide + 1 + i%2, 0, i % fieldSide})
		if _, ok := h.w.Host.SpawnMob(h.w.Dim, entityname.Cow, blockMiddle(at), 0); !ok {
			return fmt.Errorf("sim: cows cannot be spawned")
		}
	}
	return nil
}

// settle puts players from to to, who are in the world, in their places with their kits.
func (h *crowdHost) settle(ctx context.Context, from, to int) error {
	if err := h.w.setGameModes(ctx, from, to, player.GameModeSurvival); err != nil {
		return err
	}
	for i := from; i < to; i++ {
		role, name := &h.roles[h.seats[i].role], botName(i)
		move := fmt.Sprintf("/tp %s %d %d %d", name, i%plotRow-plotRow/2, h.town.floor, i/plotRow%plotRow-plotRow/2)
		if role.out > 0 {
			x, z := role.homeOf(h.seats[i].nth)
			move = fmt.Sprintf("/spreadplayers %d %d 0 %d %s", x, z, sectionSide/2, name)
		}
		if err := h.command(move); err != nil {
			return err
		}
		if err := h.equip(name); err != nil {
			return err
		}
	}
	return nil
}

// equip gives a player its role's kit, slot by slot.
func (h *crowdHost) equip(name string) error {
	i, err := strconv.Atoi(strings.TrimPrefix(name, botPrefix))
	if err != nil || i < 0 || i >= len(h.seats) {
		return fmt.Errorf("sim: %q is no player of the crowd", name)
	}
	for slot, it := range h.roles[h.seats[i].role].kit {
		if err := h.command(fmt.Sprintf("/replaceitem entity %s slot.hotbar %d %s %d", name, slot, it.name, it.count)); err != nil {
			return err
		}
	}
	return nil
}
