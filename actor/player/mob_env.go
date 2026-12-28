package player

import (
	"encoding/json"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/physics"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/game/daytime"
	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// blockNames returns the name of the block at a place in r, "" where r has none.
func (s *Host) blockNames(r *world.Region) func(cube.Pos) string {
	return func(p cube.Pos) string {
		b, ok := r.Block(p, 0)
		if !ok {
			return ""
		}
		return s.reg.Blocks.Name(b)
	}
}

// entityByID is the owner of the entity with the unique ID in r, nil when there is none. It
// scans the region: a per-region index is still to come.
func (s *Host) entityByID(r *world.Region, id behavior.ID) any {
	if id == behavior.NoID {
		return nil
	}
	sc := s.scratch()
	defer sc.done()
	sc.list = r.AppendEntities(sc.list)
	for _, e := range sc.list {
		if behavior.ID(e.UniqueID()) == id {
			return e.Owner()
		}
	}
	return nil
}

// Mob is the mob with the unique ID in r, for the changes mobs make to each other.
func (s *Host) Mob(r *world.Region, id behavior.ID) *mob.Mob {
	if o, ok := s.entityByID(r, id).(*Mob); ok && !o.gone {
		return o.m
	}
	return nil
}

// Boxes are the block's collision boxes at pos.
func (s *Host) Boxes(r *world.Region, pos cube.Pos, b uint32) []registry.Box {
	return s.shapes().At(r, pos, b)
}

// BoxesFor are the collision boxes the block has for the mob m: a mob stands on scaffolding,
// on powder snow when it walks on it or lands on it from high up, and against an end gateway.
func (s *Host) BoxesFor(r *world.Region, pos cube.Pos, b uint32, m *mob.Mob) []registry.Box {
	if props := s.reg.Blocks.Properties(b); !props.CollisionComputed {
		return props.CollisionAt(pos[0], pos[2])
	}
	box := m.Box()
	return s.shapes().ForMover(r, pos, b, &shape.Mover{
		Lo: mgl32.Vec3{box.Min.X, box.Min.Y, box.Min.Z}, Hi: mgl32.Vec3{box.Max.X, box.Max.Y, box.Max.Z},
		FallDistance: m.FallDistance(), Descending: m.Flag(physics.FlagDescendThroughBlk),
		StandsOnPowderSnow: m.WalksOnPowderSnow(),
		Riding:             m.Vehicle() != behavior.NoID, Carrying: len(m.Riders()) > 0,
	})
}

// Actor finds an entity by unique ID in r. It scans the region: a per-region index is
// still to come.
func (s *Host) Actor(r *world.Region, id behavior.ID) behavior.Actor {
	if id == behavior.NoID {
		return nil
	}
	sc := s.scratch()
	defer sc.done()
	sc.list = r.AppendEntities(sc.list)
	for _, e := range sc.list {
		if behavior.ID(e.UniqueID()) == id {
			switch o := e.Owner().(type) {
			case *ItemActor:
				if !o.taken {
					return itemEntity{o}
				}
			case *Boat:
				// A boat holds the leads of the mobs tied to it (vehicle_boat_leash.go).
				if !o.gone {
					return boatActor{o}
				}
				return nil
			}
			return actorOf(e)
		}
	}
	return nil
}

// Entities appends the players and mobs whose boxes touch b.
func (s *Host) Entities(r *world.Region, dst []behavior.Actor, self behavior.ID, b behavior.Box) []behavior.Actor {
	sc := s.scratch()
	defer sc.done()
	// Mobs whose box misses b are left out by the world from the box their snapshot set.
	sc.list = r.AppendActorsTouching(sc.list, mglVec(b.Min), mglVec(b.Max), boxReach)
	return appendTouching(dst, sc.list, self, b, actorOf)
}

// boxReach is how much wider than a box to look for entities whose boxes touch it: their
// positions are their feet or eyes, not their box.
const boxReach = 2

// Pushables appends the entities that are neither players nor mobs but that mobs push
// (EntityConfig.Pushed: projectiles with minecraft:pushable_by_entity) whose boxes touch b.
func (s *Host) Pushables(r *world.Region, dst []behavior.Actor, b behavior.Box) []behavior.Actor {
	sc := s.scratch()
	defer sc.done()
	sc.list = r.AppendPushedIn(sc.list, b.Min.X-boxReach, b.Min.Z-boxReach, b.Max.X+boxReach, b.Max.Z+boxReach)
	return appendTouching(dst, sc.list, behavior.NoID, b, func(e *world.Entity) behavior.Actor {
		if t, ok := e.Owner().(*Projectile); ok && !t.gone {
			return t.pushedActor(e)
		}
		return nil
	})
}

// appendTouching appends to dst the entities of list, as seen shows them to mobs, whose boxes
// touch b, self left out; seen returns nil for those of other kinds.
func appendTouching(dst []behavior.Actor, list []*world.Entity, self behavior.ID, b behavior.Box, seen func(*world.Entity) behavior.Actor) []behavior.Actor {
	for _, e := range list {
		a := seen(e)
		if a == nil || a.ID() == self {
			continue
		}
		if bx := a.Box(); boxesTouch(mglVec(bx.Min), mglVec(bx.Max), mglVec(b.Min), mglVec(b.Max)) {
			dst = append(dst, a)
		}
	}
	return dst
}

// Collidables appends the boats and chest boats whose boxes touch b: they carry
// is_collidable but are not mobs, so Entities leaves them out.
func (s *Host) Collidables(r *world.Region, dst []behavior.Actor, self behavior.ID, b behavior.Box) []behavior.Actor {
	sc := s.scratch()
	defer sc.done()
	sc.list = r.AppendEntitiesIn(sc.list, b.Min.X-vehicle.BoatWidth, b.Min.Z-vehicle.BoatWidth, b.Max.X+vehicle.BoatWidth, b.Max.Z+vehicle.BoatWidth)
	return appendTouching(dst, sc.list, self, b, func(e *world.Entity) behavior.Actor {
		if o, ok := e.Owner().(*Boat); ok && !o.gone {
			return boatActor{o}
		}
		return nil
	})
}

// Players appends the players in r. Players in other regions of the dimension are too far
// for any goal to reach.
func (s *Host) Players(r *world.Region, dst []behavior.Actor) []behavior.Actor {
	sc := s.scratch()
	defer sc.done()
	sc.list = r.AppendPlayers(sc.list)
	for _, e := range sc.list {
		if p, ok := e.Owner().(*Player); ok && p.entity != nil {
			dst = append(dst, playerActor{p})
		}
	}
	return dst
}

// DimensionID is the dimension's BDS number.
func (s *Host) DimensionID(d *world.Dimension) int32 { return s.dimensionID(d) }

// DefaultGameMode is the level's game mode.
func (s *Host) DefaultGameMode() int { return int(s.level.GameMode) }

// Difficulty is the level's difficulty, 0 peaceful to 3 hard. Safe from any goroutine.
func (s *Host) Difficulty() int32 { return s.difficulty.Load() }

// MobGriefing is the mobgriefing game rule.
func (s *Host) MobGriefing() bool { return s.rules().MobGriefing }

// TNTExplodes is the tntexplodes game rule.
func (s *Host) TNTExplodes() bool { return s.rules().TNTExplodes }

// SkyDarken is the sky darkening from the clock and the overworld's weather.
func (s *Host) SkyDarken(r *world.Region) int32 {
	if s.clock == nil {
		return 0
	}
	return daytime.SkyDarken(s.clock.Time(), s.clock.Cycle(), s.Rain(r), s.Thunder(r))
}

// Rain is the overworld's rain level; other dimensions have none.
func (s *Host) Rain(r *world.Region) float32 {
	w := s.weather.Load()
	if w == nil || r != nil && r.Dimension() != s.overworld {
		return 0
	}
	return w.Rain()
}

// Thunder is the overworld's thunder level.
func (s *Host) Thunder(r *world.Region) float32 {
	w := s.weather.Load()
	if w == nil || r != nil && r.Dimension() != s.overworld {
		return 0
	}
	return w.Thunder()
}

// LevelEvent sends a level event with the block's network hash as data.
func (s *Host) LevelEvent(r *world.Region, id int32, p behavior.Vec3, block string) {
	var data int32
	if block != "" {
		if b, ok := s.reg.Blocks.StateID(block, nil); ok {
			data = int32(s.reg.Blocks.Hash(b)) //nolint:gosec // hashes are sent as int32
		}
	}
	pos := mglVec(p)
	levelEvent(r, world.BlockAt(pos), pos, id, data)
}

// BreakBlock breaks the block as a mob does (a zombie through a door): the block goes
// with its break particles. Its drops are not built yet.
func (s *Host) BreakBlock(r *world.Region, p behavior.Pos, _ behavior.ID) {
	at := cube.Pos{int(p.X), int(p.Y), int(p.Z)}
	b, ok := r.Block(at, 0)
	if !ok || b == s.reg.Blocks.Air() {
		return
	}
	r.SetBlock(at, 0, s.reg.Blocks.Air())
	r.UpdateNeighbours(at)
	levelEvent(r, at, blockCenter(at), packet.LevelEventParticlesDestroyBlock, int32(s.reg.Blocks.Hash(b))) //nolint:gosec // hashes are sent as int32
}

// MobDestroyBlock breaks the block the mob walked into, with its drops (mob.BlockBreaker).
func (s *Host) MobDestroyBlock(r *world.Region, p behavior.Pos, by *mob.Mob) {
	at := cube.Pos{int(p.X), int(p.Y), int(p.Z)}
	b, ok := r.Block(at, 0)
	if !ok || b == s.reg.Blocks.Air() {
		return
	}
	s.FallBlock(r, at, b)
	if m, ok := s.entityByID(r, by.ID()).(*Mob); ok && !s.vibrationIgnored(r, gameevent.BlockDestroy, footing{}, b, true) {
		r.PostGameEvent(world.GameEvent{ID: int32(gameevent.BlockDestroy), Pos: blockCenter(at), Source: m})
	}
}

// SetBlock places the block a goal chose (an enderman's held block, a sheep's grass).
func (s *Host) SetBlock(r *world.Region, p behavior.Pos, b behavior.PlacedBlock, _ behavior.ID) {
	if id, ok := b.Data.(uint32); ok && s.reg.Blocks.Name(id) == b.Name {
		at := cube.Pos{int(p.X), int(p.Y), int(p.Z)}
		r.SetBlock(at, 0, id)
		r.UpdateNeighbours(at)
		return
	}
	states := map[string]any(nil)
	if b.State != "" {
		states = map[string]any{b.State: b.Value}
	}
	id, ok := s.reg.Blocks.StateID(b.Name, states)
	if b.States != "" {
		// States as an entity file writes them go on top of the block's default state.
		var named map[string]any
		if id, ok = s.reg.Blocks.Block(b.Name); ok && json.Unmarshal([]byte(b.States), &named) == nil {
			for k, v := range named {
				switch n := v.(type) {
				case float64:
					id = s.withState(id, k, int32(n))
				case bool:
					id = s.withState(id, k, nbtnum.Bool(n))
				default:
					id = s.withState(id, k, v)
				}
			}
		}
	}
	if !ok {
		// A block named without its state (a trail's snow_layer) is its default state.
		if id, ok = s.reg.Blocks.Block(b.Name); !ok {
			return
		}
	}
	if b.State == statename.TurtleEggCount && b.Value >= 0 && int(b.Value) < len(eggCounts) {
		id = s.withState(id, statename.TurtleEggCount, eggCounts[b.Value])
	}
	at := cube.Pos{int(p.X), int(p.Y), int(p.Z)}
	r.SetBlock(at, 0, id)
	r.UpdateNeighbours(at)
}

// Particle spawns a named particle effect for the players near it.
func (s *Host) Particle(r *world.Region, name string, p behavior.Vec3) {
	r.SpawnParticle(name, mglVec(p))
}

// actorOf is the entity as the mob runtime sees it: players and mobs, nil for the rest. A
// mob is its snapshot, since it may be thinking on another core; players do not change
// while mobs think.
func actorOf(e *world.Entity) behavior.Actor {
	switch o := e.Owner().(type) {
	case *Player:
		if o.entity != nil {
			return playerActor{o}
		}
	case *Mob:
		if !o.gone {
			return o.m.Snapshot()
		}
	case *LeashKnot:
		if !o.gone {
			return knotActor(behavior.ID(e.UniqueID()), vec(e.Position()))
		}
	}
	return nil
}

// --- mob.BlockEnv ---

// ItemBlock is the block a mob's carried item places, as a player's placing finds it: the
// item's own saved state, its Data the state ID.
func (s *Host) ItemBlock(it behavior.Item) (behavior.PlacedBlock, bool) {
	id, ok := s.itemBlock(realStack(it))
	if !ok {
		return behavior.PlacedBlock{}, false
	}
	return behavior.PlacedBlock{Name: s.reg.Blocks.Name(id), Data: id}, true
}

// BlockItem is one of the block as an item, ItemStack(block, 1): the block's state kept on
// the stack, as BDS's take_block makes it, so the block put down again is the one taken.
func (s *Host) BlockItem(b behavior.Block) behavior.Item {
	blocks := s.reg.Blocks
	id, ok := b.Data.(uint32)
	if !ok {
		if id, ok = blocks.Block(b.Name); !ok {
			return behavior.Item{Name: b.Name, Count: 1}
		}
	}
	st := ItemStack{Name: blocks.Name(id), Count: 1, Block: map[string]any{nbtkey.BlockName: blocks.Name(id), nbtkey.States: blocks.States(id), nbtkey.Version: blocks.Version(id)}}
	return behavior.Item{Name: st.Name, Count: 1, Data: st}
}

// MayPlace is a block's mayPlace at pos for a mob putting it down on the block below: what
// holds attached blocks, the plants' soil and survival, and no entity that blocks building
// in the way. A player's reach and its own box are not asked.
func (s *Host) MayPlace(r *world.Region, p behavior.Pos, block string) bool {
	id, ok := s.reg.Blocks.Block(block)
	if !ok || r == nil {
		return false
	}
	pos := cube.Pos{int(p.X), int(p.Y), int(p.Z)}
	if s.reg.Blocks.Name(id) == blockname.SnowLayer && s.falling != nil && !s.falling.SnowSurvives(r, pos) {
		// TopSnowBlock's mayPlace is its survive check (the snow golem's trail).
		return false
	}
	if !s.attach.MayPlace(r, pos, id, cube.FaceUp) {
		return false
	}
	if s.farm != nil && !s.farm.MayPlace(r, pos, id) {
		return false
	}
	return !s.obstructed(r, pos, id)
}
