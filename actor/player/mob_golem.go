package player

import (
	"maps"
	"math"
	"math/rand/v2"
	"slices"

	"github.com/helix-bedrock/entity/eventname"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/internal/nbtnum"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// The iron golem's own attack and hurt, matching BDS:
//
//   - every attack, hit or not, plays the throw sound at the golem;
//   - a hit also throws the target up by 0.4, scaled by what its knockback
//     resistance lets through, on top of the normal knockback;
//   - when a hurt moves its health into another quarter (under 25, 50, 75 or
//     above), it plays the crack sound; the client draws the cracks from its health.
//
// The damage (7 to 21) is its minecraft:attack, as vanilla's data has it.

const (
	golemLift       = 0.4
	soundGolemThrow = "throw"
	soundGolemCrack = "irongolem.crack"
)

// golemCrackLevel is which crack a golem shows at health h.
func golemCrackLevel(h int32) int32 {
	switch {
	case h < 25:
		return 0
	case h < 50:
		return 1
	case h < 75:
		return 2
	}
	return 3
}

// isGolem reports an iron golem.
func (m *Mob) isGolem() bool { return m.m.Type() == entityname.IronGolem }

// golemSound plays one of the golem's sounds at it.
func (m *Mob) golemSound(name string) {
	if m.entity == nil || m.entity.Region() == nil {
		return
	}
	m.entity.Send(soundEvent{name: name, pos: m.entity.Position(), extra: -1, entity: m.m.Type(), actor: m.entity.UniqueID()}.packet())
}

// golemThrowPlayer throws a hit player up.
func (m *Mob) golemThrowPlayer(p *Player) {
	if p.dead() {
		return
	}
	p.move.velocity[1] += golemLift * max(1-p.attributes.get(attrKnockbackResistance), 0)
	p.send(&packet.SetActorMotion{EntityRuntimeID: p.runtimeID, Velocity: p.move.velocity, Tick: p.entity.Tick()})
	p.flush()
}

// golemThrowMob throws a hit mob up.
func (m *Mob) golemThrowMob(o *Mob) {
	if o.Dead() || o.entity == nil {
		return
	}
	v := o.m.Body().Vel
	v.Y += golemLift * max(1-o.m.KnockbackResistance(), 0)
	o.m.Knock(v)
	o.entity.Send(&packet.SetActorMotion{EntityRuntimeID: o.entity.RuntimeID(), Velocity: mgl32.Vec3{v.X, v.Y, v.Z}, Tick: o.entity.Tick()})
}

// golemCracked plays the crack sound when a hurt of dealt changed the golem's crack.
func (m *Mob) golemCracked(dealt float32) {
	now := m.m.Health()
	before := int32(math.Ceil(float64(m.m.HealthValue() + dealt)))
	if golemCrackLevel(now) != golemCrackLevel(before) {
		m.golemSound(soundGolemCrack)
	}
}

// Building an iron golem, matching BDS: placing a carved or lit pumpkin checks the
// pattern
//
//	~^~
//	###
//	~#~
//
// with ^ the pumpkin, # iron blocks and ~ air, standing upright with its arms along
// X or Z. A match spawns an iron golem with its minecraft:from_player event (so it
// never turns on players) at the bottom block's centre, then breaks the pattern's
// blocks with their break particles. The snow golem's pattern, a pumpkin on two snow
// blocks, is checked first; its golem has no event and stands 0.05 above the bottom snow
// block's centre. Not built yet: the copper golem and patterns lying on their side.

const (
	// snowGolemLift is how far above the bottom snow block the snow golem appears.
	snowGolemLift   = 0.05
	eventFromPlayer = "minecraft:from_player"
)

// buildGolem builds an iron golem if the pumpkin placed at head completes one.
func (s *Host) buildGolem(r *world.Region, head cube.Pos) {
	name := func(p cube.Pos) string {
		b, ok := r.Block(p, 0)
		if !ok {
			return ""
		}
		return s.reg.Blocks.Name(b)
	}
	if n := name(head); n != blockname.CarvedPumpkin && n != blockname.LitPumpkin {
		return
	}
	body, feet := head.Side(cube.FaceDown), head.Side(cube.FaceDown).Side(cube.FaceDown)
	if name(body) == blockname.Snow && name(feet) == blockname.Snow {
		s.buildSnowGolem(r, head, body, feet)
		return
	}
	if s.buildCopperGolem(r, head, body, name(body)) {
		return
	}
	if name(body) != blockname.IronBlock || name(feet) != blockname.IronBlock {
		return
	}
	for _, arm := range [2][2]cube.Face{{cube.FaceWest, cube.FaceEast}, {cube.FaceNorth, cube.FaceSouth}} {
		a, b := body.Side(arm[0]), body.Side(arm[1])
		if name(a) != blockname.IronBlock || name(b) != blockname.IronBlock {
			continue
		}
		air := s.reg.Blocks.Name(s.reg.Blocks.Air())
		if name(head.Side(arm[0])) != air || name(head.Side(arm[1])) != air || name(feet.Side(arm[0])) != air || name(feet.Side(arm[1])) != air {
			continue
		}
		pos := mgl32.Vec3{float32(feet[0]) + 0.5, float32(feet[1]), float32(feet[2]) + 0.5}
		o, ok := s.newMob(entityname.IronGolem, pos, 0, definition.InitEvent, eventFromPlayer)
		if !ok || !o.spawnAllowed(r, SpawnBuilt) {
			return
		}
		for _, p := range [5]cube.Pos{head, a, body, b, feet} {
			s.breakForGolem(r, p)
		}
		o.add(r)
		return
	}
}

// buildSnowGolem spawns a snow golem for the pattern and breaks its blocks.
func (s *Host) buildSnowGolem(r *world.Region, head, body, feet cube.Pos) {
	pos := mgl32.Vec3{float32(feet[0]) + 0.5, float32(feet[1]) + snowGolemLift, float32(feet[2]) + 0.5}
	o, ok := s.newMob(entityname.SnowGolem, pos, 0, definition.InitSpawned, "")
	if !ok || !o.spawnAllowed(r, SpawnBuilt) {
		return
	}
	for _, p := range [3]cube.Pos{head, body, feet} {
		s.breakForGolem(r, p)
	}
	o.add(r)
}

// breakForGolem turns a pattern block to air with its break particles.
func (s *Host) breakForGolem(r *world.Region, pos cube.Pos) {
	b, ok := r.Block(pos, 0)
	if !ok || !r.SetBlock(pos, 0, s.reg.Blocks.Air()) {
		return
	}
	r.UpdateNeighbours(pos)
	levelEvent(r, pos, blockCenter(pos), packet.LevelEventParticlesDestroyBlock, int32(s.reg.Blocks.Hash(b))) //nolint:gosec // hashes are sent as int32
}

// The copper golem: a pumpkin on one copper block of any oxidation stage, waxed or not. The
// golem starts at the block's stage through its from_player event, the pumpkin breaks, and
// the block becomes a copper chest of the same stage and wax, facing as the pumpkin did.
// The pattern and events are the entity file's; that the golem itself never starts waxed
// and where the chest faces are assumed, not read from BDS.

// copperGolemEvents are the golem's spawn events by oxidation stage.
var copperGolemEvents = [...]string{
	eventname.FromPlayerDefault, eventname.FromPlayerExposed, eventname.FromPlayerWeathered, eventname.FromPlayerOxidized,
}

// copperBlocks are the full copper blocks by oxidation stage, not waxed and waxed.
var copperBlocks = [...][2]string{
	{blockname.CopperBlock, blockname.WaxedCopper},
	{blockname.ExposedCopper, blockname.WaxedExposedCopper},
	{blockname.WeatheredCopper, blockname.WaxedWeatheredCopper},
	{blockname.OxidizedCopper, blockname.WaxedOxidizedCopper},
}

// copperChests are the copper chests, as copperBlocks.
var copperChests = [...][2]string{
	{blockname.CopperChest, blockname.WaxedCopperChest},
	{blockname.ExposedCopperChest, blockname.WaxedExposedCopperChest},
	{blockname.WeatheredCopperChest, blockname.WaxedWeatheredCopperChest},
	{blockname.OxidizedCopperChest, blockname.WaxedOxidizedCopperChest},
}

// copperBlockStage is the stage of a full copper block and whether it is waxed; ok is false
// for any other block.
func copperBlockStage(name string) (stage int, waxed, ok bool) {
	for stage, blocks := range copperBlocks {
		if i := slices.Index(blocks[:], name); i >= 0 {
			return stage, i == 1, true
		}
	}
	return 0, false, false
}

// facingYaw is the yaw that looks the way of a block's facing state, 0 for a word that is none.
func facingYaw(facing string) float32 {
	c, _ := direction.Parse(facing)
	return c.Yaw()
}

// buildCopperGolem builds a copper golem if body is a copper block under the pumpkin at head.
func (s *Host) buildCopperGolem(r *world.Region, head, body cube.Pos, bodyName string) bool {
	stage, waxed, ok := copperBlockStage(bodyName)
	if !ok {
		return false
	}
	blocks := s.reg.Blocks
	chestName := copperChests[stage][nbtnum.Bool(waxed)]
	chest, ok := blocks.Block(chestName)
	if !ok {
		return false
	}
	var yaw float32
	if pumpkin, ok := r.Block(head, 0); ok {
		if facing, ok := blocks.States(pumpkin)[statename.CardinalDirection].(string); ok {
			states := maps.Clone(blocks.States(chest))
			states[statename.CardinalDirection] = facing
			if id, ok := blocks.StateID(chestName, states); ok {
				chest = id
			}
			yaw = facingYaw(facing)
		}
	}
	pos := mgl32.Vec3{float32(body[0]) + 0.5, float32(body[1]), float32(body[2]) + 0.5}
	o, ok := s.newMob(entityname.CopperGolem, pos, yaw, definition.InitEvent, copperGolemEvents[stage])
	if !ok || !o.spawnAllowed(r, SpawnBuilt) {
		return true
	}
	s.breakForGolem(r, head)
	if b, ok := r.Block(body, 0); ok {
		levelEvent(r, body, blockCenter(body), packet.LevelEventParticlesDestroyBlock, int32(blocks.Hash(b))) //nolint:gosec // hashes are sent as int32
	}
	if r.SetBlock(body, 0, chest) {
		r.UpdateNeighbours(body)
	}
	o.add(r)
	return true
}

// The copper golem statue. A fully oxidized copper golem places the statue block and sends
// it minecraft:serialize_entity: the block takes the golem in, the golem is told it worked
// and goes. An axe on an unwaxed statue scraped back to fresh copper lets the golem out
// again with minecraft:from_serialized_entity; any other click that is not waxing or
// scraping turns the statue to its next pose.
//
// The events are the entity file's; the save layout, the four poses, the refusal of a
// second golem and the pose sound are BDS's.
const (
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
	return blockfamily.CopperGolemStatue.Has(g.s.reg.Blocks.Name(block))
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

// ComparatorSignal is one more than the pose, as BDS.
func (g *GolemStatue) ComparatorSignal(*world.Region, cube.Pos) int32 {
	return min(max(g.pose, 0), comparatorTop) + 1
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
	if !blockfamily.CopperGolemStatue.Has(blocks.Name(u.Block)) {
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
	yaw := facingYaw(facing)
	at := mgl32.Vec3{float32(pos[0]) + 0.5, float32(pos[1]), float32(pos[2]) + 0.5}
	var o *Mob
	if g != nil && g.actor != nil {
		data := maps.Clone(g.actor)
		data[nbtkey.Pos] = []any{at[0], at[1], at[2]}
		data[nbtkey.Rotation] = []any{yaw, float32(0)}
		id := s.newUniqueID()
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
	o.add(r)
	o.m.RunEvent(eventFromSerialized)
	return true
}
