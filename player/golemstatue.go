package player

import (
	"maps"
	"math/rand/v2"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/definition"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// The copper golem statue. A fully oxidized copper golem places the statue block and sends
// it minecraft:serialize_entity: the block takes the golem in, the golem is told it worked
// and goes. An axe on an unwaxed statue scraped back to fresh copper lets the golem out
// again with minecraft:from_serialized_entity; any other click that is not waxing or
// scraping turns the statue to its next pose.
//
// The events are the entity file's; the save layout, the four poses, the refusal of a
// second golem and the pose sound are BDS's.
const (
	golemStatueFamily   = "copper_golem_statue"
	golemStatueActorTag = "Actor"
	golemStatuePoseTag  = "Pose"
	golemStatueIDTag    = "ActorIdentifier"
	golemStatueDataTag  = "SaveData"
	golemStatuePoses    = 4
	soundStatuePose     = "activate"

	eventSerializeEntity = "minecraft:serialize_entity"
	eventSerializeDone   = "minecraft:serialize_entity_succeeded"
	eventSerializeFailed = "minecraft:serialize_entity_failed"
	eventFromSerialized  = "minecraft:from_serialized_entity"
)

// GolemStatue is a copper golem statue's block entity: its pose and the golem inside, if
// one turned into it. Runs: owner of its chunk.
type GolemStatue struct {
	s     *Host
	saved map[string]any
	actor map[string]any
	pose  int32
	chunk world.ChunkHandle
}

// isGolemStatue reports a copper golem statue block of any stage.
func isGolemStatue(name string) bool { return strings.HasSuffix(name, golemStatueFamily) }

func (s *Host) golemStatueAt(r *world.Region, pos cube.Pos) *GolemStatue {
	be, ok := r.BlockEntity(pos)
	if !ok {
		return nil
	}
	st, _ := be.(*GolemStatue)
	return st
}

// BindBlockEntity keeps the chunk the statue is in.
func (g *GolemStatue) BindBlockEntity(h world.ChunkHandle) { g.chunk = h }

// KeepBlockEntity keeps the statue while its copper changes stage or wax.
func (g *GolemStatue) KeepBlockEntity(block uint32) bool {
	return isGolemStatue(g.s.reg.Blocks.Name(block))
}

func (s *Host) loadGolemStatue(saved map[string]any) *GolemStatue {
	g := &GolemStatue{s: s, saved: maps.Clone(saved)}
	if in, ok := saved[golemStatueActorTag].(map[string]any); ok {
		// A golem is kept only with both its type and its save.
		if id, _ := in[golemStatueIDTag].(string); id != "" {
			g.actor, _ = in[golemStatueDataTag].(map[string]any)
		}
	}
	g.pose, _ = saved[golemStatuePoseTag].(int32)
	delete(g.saved, golemStatueActorTag)
	delete(g.saved, golemStatuePoseTag)
	return g
}

// SaveData is the statue's save: its pose and the golem inside.
func (g *GolemStatue) SaveData(pos cube.Pos) map[string]any {
	m := g.NetworkData(pos)
	if g.actor != nil {
		m[golemStatueActorTag] = map[string]any{golemStatueIDTag: entityname.CopperGolem, golemStatueDataTag: g.actor}
	}
	return m
}

// NetworkData is what the client draws the statue from: its pose.
func (g *GolemStatue) NetworkData(pos cube.Pos) map[string]any {
	m := maps.Clone(g.saved)
	if m == nil {
		m = map[string]any{nbtkey.IsMovable: uint8(1)}
	}
	m[nbtkey.ID] = nbtkey.BlockEntityCopperGolemStatue
	m[nbtkey.X], m[nbtkey.Y], m[nbtkey.Z] = int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
	m[golemStatuePoseTag] = g.pose
	return m
}

// setPose changes the pose and tells the clients.
func (g *GolemStatue) setPose(r *world.Region, pos cube.Pos, pose int32) {
	if g.pose == pose {
		return
	}
	g.pose = pose
	g.chunk.Changed()
	r.SendBlockEntity(pos)
}

// serializeGolem is minecraft:serialize_entity on a statue: the statue takes the golem in
// with a random pose, and the golem hears that it worked. A statue that already holds a
// golem refuses, and the golem hears that instead.
func (s *Host) serializeGolem(r *world.Region, pos cube.Pos, by *mob.Mob) {
	g := s.golemStatueAt(r, pos)
	o, ok := s.entityByID(r, by.ID()).(*Mob)
	if g == nil || !ok || o.gone || o.entity == nil {
		return
	}
	if g.actor != nil {
		o.m.RunEvent(eventSerializeFailed)
		return
	}
	saved, ok := o.saveEntity(o.entity)
	if !ok {
		return
	}
	g.actor = saved.Data
	g.chunk.Changed()
	g.setPose(r, pos, rand.Int32N(golemStatuePoses)) //nolint:gosec // game randomness
	o.m.RunEvent(eventSerializeDone)
}

// useGolemStatue is a click on a statue that is not waxing or scraping: an axe on a fresh,
// unwaxed one lets the golem out, anything else turns the pose.
func (p *Player) useGolemStatue(r *world.Region, u *BlockUse) bool {
	blocks := p.s.reg.Blocks
	if !isGolemStatue(blocks.Name(u.Block)) {
		return false
	}
	in, ok := p.s.coppers.Of(u.Block)
	if !ok {
		return false
	}
	axe := p.holdsAxe()
	if axe && (in.Waxed || in.Stage > 0) || p.inventory.Held().Name == itemname.Honeycomb && !in.Waxed {
		return false
	}
	g := p.s.golemStatueAt(r, u.Pos)
	if !axe {
		if g != nil {
			g.setPose(r, u.Pos, (g.pose+1)%golemStatuePoses)
			playSound(r, u.Pos, p.s.blockSound(soundStatuePose, blockVec(u.Pos), u.Block), nil)
		}
		return true
	}
	if !p.s.releaseGolem(r, u.Pos, u.Block) {
		return true
	}
	if !p.creative() {
		p.hurtHeld(axeWear)
	}
	p.flush()
	return true
}

// releaseGolem turns the statue at pos back into a copper golem: the one inside it, or a
// new one for a statue that never held one.
func (s *Host) releaseGolem(r *world.Region, pos cube.Pos, block uint32) bool {
	blocks := s.reg.Blocks
	g := s.golemStatueAt(r, pos)
	facing, _ := blocks.States(block)[statename.CardinalDirection].(string)
	yaw := map[string]float32{"south": 0, "west": 90, "north": 180, "east": -90}[facing]
	at := mgl32.Vec3{float32(pos[0]) + 0.5, float32(pos[1]), float32(pos[2]) + 0.5}
	var o *Mob
	if g != nil && g.actor != nil {
		data := maps.Clone(g.actor)
		data[nbtkey.Pos] = []any{at[0], at[1], at[2]}
		data[nbtkey.Rotation] = []any{yaw, float32(0)}
		id := itemUniqueIDBase | rand.Int64N(itemUniqueIDBase) //nolint:gosec // an entity ID, not a secret
		o, _, _, _ = s.restoreMob(chunk.Entity{ID: id, Data: data}, entityname.CopperGolem)
	}
	if o == nil {
		var made bool
		if o, made = s.newMob(entityname.CopperGolem, at, yaw, definition.InitSpawned, ""); !made {
			return false
		}
	}
	if g != nil {
		g.actor = nil
	}
	if !r.SetBlock(pos, 0, blocks.Air()) {
		return false
	}
	r.UpdateNeighbours(pos)
	levelEvent(r, pos, blockCenter(pos), packet.LevelEventScrape, 0)
	o.add(r.Dimension())
	o.m.RunEvent(eventFromSerialized)
	return true
}
