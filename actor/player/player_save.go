package player

import (
	"maps"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// load reads the player's saved data: where they were, and the unique ID
// BDS gave them.
func (p *Player) load() (pos mgl32.Vec3, rot world.Rotation, ok bool, err error) {
	data, found, err := p.s.playerStore.LoadPlayer(p.ids)
	if !found || err != nil {
		return pos, rot, false, err
	}
	p.saved = data
	if id, isInt := data[nbtkey.PlayerDimension].(int32); isInt {
		if d := p.s.dimension(mcdb.Dimension(id)); d != nil {
			p.dim = d
		}
	}
	p.reseatTicks = reseatTicks
	if mode, isInt := data[nbtkey.PlayerGameMode].(int32); isInt {
		p.gameMode = mode
	}
	p.abilities.load(data)
	// The effects first: Health Boost's maximum has to be there for the health above 20 it gave.
	p.loadEffects(data)
	p.attributes.load(data)
	// A player saved dead, who left on the death screen, comes back alive (see reviveOnJoin);
	// its effects ended with its death.
	savedDead := p.dead()
	if savedDead {
		p.effects = nil
		p.applyEffectModifiers()
	}
	p.loadArmorVisibility(data)
	p.loadRecipeUnlocking(data)
	p.inventory.load(data, func() int32 { return p.s.stackIDs.Add(1) })
	p.froglights = p.inventory.countFroglights()
	p.inventory.offload(p.s)
	p.uiLeftovers = p.inventory.takeUIItems(p.s.reg, func() int32 { return p.s.stackIDs.Add(1) }, !savedDead)
	p.loadSpawn(data)
	p.loadFogs(data)
	p.loadAir(data)
	p.warden.load(data)
	p.loadRaidOmen(data)
	p.loadDeath(data)
	p.loadShoulders(data)
	if ticks, isInt := data[sinceRestTag].(int32); isInt {
		p.sleep.sinceRest.Store(ticks)
	}
	if seed, isInt := data[enchantSeedTag].(int32); isInt {
		p.enchant.seed, p.enchant.seeded = seed, true
	}
	if id, isInt := data[nbtkey.UniqueID].(int64); isInt {
		p.uniqueID = id
	}
	if r, isList := floats(data[nbtkey.Rotation]); isList && len(r) == 2 {
		rot = world.Rotation{Yaw: r[0], Pitch: r[1], HeadYaw: r[0]}
	}
	if savedDead {
		return p.reviveOnJoin(), rot, true, nil
	}
	if v, isList := floats(data[nbtkey.Pos]); isList && len(v) == 3 {
		return mgl32.Vec3{v[0], v[1], v[2]}, rot, true, nil
	}
	return pos, rot, false, nil
}

// floats reads an NBT list of floats.
func floats(v any) ([]float32, bool) {
	switch l := v.(type) {
	case []float32:
		return l, true
	case []any:
		out := make([]float32, 0, len(l))
		for _, x := range l {
			f, ok := x.(float32)
			if !ok {
				return nil, false
			}
			out = append(out, f)
		}
		return out, true
	}
	return nil, false
}

// autoSave saves an online player every world.DefaultAutoSaveTicks, at its own point in
// the interval, so a crash or a kill loses at most that much of it. Helix's own: BDS saves
// a player when it leaves. Not while it moves between dimensions, when its position is
// not settled. Runs: the player's region.
func (p *Player) autoSave() {
	if p.entity == nil || p.moving != nil {
		return
	}
	r := p.entity.Region()
	if r == nil || (uint64(r.CurrentTick())+p.runtimeID)%world.DefaultAutoSaveTicks != 0 { //nolint:gosec // ticks are never negative
		return
	}
	p.saveNow()
}

// saveNow saves a player in the world, with the chunks and players it moved items to or from
// since they were last saved (world.Region.SaveTied). Runs: the player's region.
func (p *Player) saveNow() {
	if r := p.entity.Region(); r == nil || !r.SaveTied(p.entity) {
		p.save(p.entity.Position(), p.entity.Rotation())
	}
}

// savedWith is the player's data for a save together with chunks.
func (p *Player) savedWith(e *world.Entity) (mcdb.LinkedPlayer, bool) {
	return mcdb.LinkedPlayer{IDs: p.ids, Data: p.saveCopy(e.Position(), e.Rotation())}, true
}

// save writes the player back where BDS keeps players, from the state the
// entity had when it was removed. The saved Pos is the eye position, as
// the client reports it and StartGame takes it.
func (p *Player) save(pos mgl32.Vec3, rot world.Rotation) {
	data := p.saved
	if data == nil {
		data = map[string]any{}
	}
	p.fillSaveData(data, pos, rot)
	if err := p.s.playerStore.StorePlayer(p.ids, data); err != nil {
		p.s.log.Error("save player", "name", p.name, "err", err)
	}
}

// saveCopy is the player's saved data as save writes it, in a map of its own, for a save
// that runs on another goroutine.
func (p *Player) saveCopy(pos mgl32.Vec3, rot world.Rotation) map[string]any {
	data := maps.Clone(p.saved)
	if data == nil {
		data = map[string]any{}
	}
	p.fillSaveData(data, pos, rot)
	return data
}

// fillSaveData writes the player's state into data.
func (p *Player) fillSaveData(data map[string]any, pos mgl32.Vec3, rot world.Rotation) {
	dim := p.dim
	if from := p.portal.back; p.portal.arrival != nil && from.dim != nil {
		// Helix's own rule: on the loading screen it stands where nothing is made ready for it yet,
		// inside rock or over the End's void before its platform is there. It comes back
		// where it set out.
		dim, pos, rot = from.dim, from.pos, from.rot
	}
	data[nbtkey.Pos] = []float32{pos[0], pos[1], pos[2]}
	data[nbtkey.Rotation] = []float32{rot.Yaw, rot.Pitch}
	data[nbtkey.PlayerDimension] = p.s.dimensionID(dim)
	data[nbtkey.UniqueID] = p.uniqueID
	if p.entity != nil {
		p.entity.SaveTags(data)
	}
	data[nbtkey.PlayerGameMode] = p.gameMode
	p.abilities.save(data)
	p.attributes.save(data)
	p.saveEffects(data)
	p.saveArmorVisibility(data)
	p.saveRecipeUnlocking(data)
	p.inventory.save(data)
	p.saveSpawn(data)
	p.saveFogs(data)
	p.saveAir(data)
	p.warden.save(data)
	p.saveRaidOmen(data)
	p.saveDeath(data)
	p.saveShoulders(data)
	data[sinceRestTag] = p.sleep.sinceRest.Load()
	if p.enchant.seeded {
		data[enchantSeedTag] = p.enchant.seed
	}
}

// playerIDs are the IDs BDS files a player's data under: the Xbox identity
// (derived from the XUID, so only signed-in players have it) and the UUID
// the client signs itself.
func playerIDs(identity, selfSigned, xuid string) mcdb.PlayerIDs {
	ids := mcdb.PlayerIDs{SelfSignedID: selfSigned}
	if xuid != "" {
		ids.MsaID = identity
	}
	return ids
}

// reviveOnJoin brings back alive a player saved dead, as BDS does when one who left on the
// death screen joins again: health, hunger, saturation and exhaustion at their defaults, and
// placed straight at its respawn point with no spawn search: the spot it stood on when its
// bed or anchor was set, in that point's dimension, else the world spawn. It returns the eye
// position to join at. It runs before the player has an entity, so it sends nothing: the
// join packets carry the new values.
//
// The respawn sequence cannot run here instead: a client that joins is not on the death
// screen, so it never answers it, and the server would keep a player its client shows alive
// as dead, refusing every action.
func (p *Player) reviveOnJoin() mgl32.Vec3 {
	for _, kv := range [...]struct {
		idx int
		v   float32
	}{
		{attrHealth, p.attributes.maximum(attrHealth)},
		{attrHunger, p.attributes.maximum(attrHunger)},
		{attrSaturation, playerAttributes[attrSaturation].def},
		{attrExhaustion, playerAttributes[attrExhaustion].def},
	} {
		p.attributes.set(kv.idx, kv.v)
	}
	p.respawn = respawnNone
	p.sleep.sinceRest.Store(restedTicks)
	sp := p.spawn
	dim := p.s.overworld
	if sp.set && sp.dim == spawnNether {
		dim = p.s.nether
	}
	if sp.forced() {
		dim = p.respawnDimension()
	}
	if !sp.set || dim == nil {
		p.dim = p.s.overworld
		eyes, _ := p.worldSpawn()
		return eyes
	}
	p.dim = dim
	return positionIn(sp.stand)
}

// chunkPosOf is the chunk holding block column x, z.
func chunkPosOf(x, z int) mcdb.ChunkPos {
	return mcdb.ChunkPos{int32(x >> 4), int32(z >> 4)} //nolint:gosec // chunk coordinates fit int32
}
