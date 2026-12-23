package player

import (
	"maps"
	"math"
	"slices"
	"strconv"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/attribute"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"

	"github.com/helix-bedrock/helix-data/entityname"
)

// Mobs saved with their chunk, in BDS 1.26.60's actor format, so a BDS world's mobs load
// in Helix and Helix's in BDS. The field names and order are BDS's:
// UniqueID, Pos, Rotation, Motion, CustomName, CustomNameVisible,
// FallDistance, OnGround, Invulnerable, PortalCooldown, IsGlobal, IsAutonomous,
// LastDimensionId, LinksTag, LootDropped, Color, Color2, Strength, StrengthMax, Sheared,
// IsIllagerCaptain, OwnerNew, Sitting, IsBaby, IsTamed, IsTrusting, IsOrphaned, IsAngry,
// IsOutOfControl, Variant, MarkVariant, Saddled, Chested, ShowBottom, IsGliding,
// IsSwimming, IsEating, IsScared, IsStunned, IsRoaring, SkinID; then the Mob's:
// Mainhand, Offhand, Armor, HurtTime, DeathTime, Dead, Surface,
// NaturalSpawn, TargetID, Attributes, ActiveEffects; and the components' own: identifier,
// definitions (the group stack), Persistent (read back into the same
// persistent marker a name tag adds), Fire, Air.
//
// What Helix runs is written from the live mob; every other field the mob was loaded with
// (Tags, LinksTag, trade data, effects, component timers) is written back unchanged, so
// nothing a BDS world holds is lost. Not saved yet beyond that: component timers that
// Helix keeps (age, breeding cooldown, anger time), effects and equipment drop chances;
// those start fresh on load. Mobs of a type with no definition stay in the chunk's data
// untouched.

// BDS's mob save keys that Helix reads back.
const (
	mobKeyCustomNameVisible = "CustomNameVisible"
	mobKeyFire              = "Fire"
	mobKeySurface           = "Surface"
	mobKeyNaturalSpawn      = "NaturalSpawn"
	mobKeyDead              = "Dead"
	// actorKeyIsGlobal is BDS's global flag (TAG_Byte, 0 or 1): a global actor ticks every
	// tick wherever it is, not only in a simulation zone. Any actor saved with it set loads
	// as global.
	actorKeyIsGlobal = "IsGlobal"
	// mobKeyOwner is the owner's unique ID, -1 for none (BDS's invalid ID, as NoID).
	mobKeyOwner  = "OwnerNew"
	mobKeyTarget = "TargetID"
)

// mobFlagKeys are the saved bytes BDS writes from actor flags.
var mobFlagKeys = []struct {
	key  string
	flag int
}{
	{"Sheared", protocol.EntityDataFlagSheared}, {"Sitting", protocol.EntityDataFlagSitting},
	{"IsBaby", protocol.EntityDataFlagBaby}, {"IsTamed", protocol.EntityDataFlagTamed},
	{"IsTrusting", protocol.EntityDataFlagTrusting}, {"IsOrphaned", protocol.EntityDataFlagOrphaned},
	{"IsAngry", protocol.EntityDataFlagAngry}, {"Saddled", protocol.EntityDataFlagSaddled},
	{"Chested", protocol.EntityDataFlagChested}, {"ShowBottom", protocol.EntityDataFlagShowBottom},
	{"IsGliding", protocol.EntityDataFlagGliding}, {"IsSwimming", protocol.EntityDataFlagSwimming},
	{"IsPregnant", behavior.FlagHasEgg},
	{"IsEating", protocol.EntityDataFlagEating}, {"IsScared", protocol.EntityDataFlagScared},
	{"IsStunned", protocol.EntityDataFlagStunned}, {"IsRoaring", protocol.EntityDataFlagRoaring},
}

// mobDataKeys are the saved values BDS writes from actor data; Color and
// Color2 are bytes, the rest ints.
var mobDataKeys = []struct {
	key   string
	data  uint32
	asByt bool
}{
	{"Color", protocol.EntityDataKeyColorIndex, true}, {"Color2", protocol.EntityDataKeyColorTwoIndex, true},
	{"Strength", protocol.EntityDataKeyStrength, false}, {"StrengthMax", protocol.EntityDataKeyStrengthMax, false},
	{"Variant", protocol.EntityDataKeyVariant, false}, {"MarkVariant", protocol.EntityDataKeyMarkVariant, false},
	{"SkinID", protocol.EntityDataKeySkinID, false},
}

// mobKeyHorns is a goat's horns, saved for goats only.
const mobKeyHorns = "GoatHornCount"

// mobKeyBat is a bat's resting flag, saved for bats only.
const (
	mobKeyBat = "BatFlags"
)

// saveEntity is the mob as BDS saves it with its chunk. A dead or removed mob is not saved,
// but for a wither in its long death.
func (o *Mob) saveEntity(e *world.Entity) (chunk.Entity, bool) {
	if o.gone || o.m.Dead() && (o.wither == nil || o.wither.dying <= 0) {
		return chunk.Entity{}, false
	}
	prevAttrs := o.saved[nbtkey.Attributes]
	data := make(map[string]any, max(len(o.saved), o.saveKeys))
	maps.Copy(data, o.saved)
	for k, v := range o.bucketData() {
		data[k] = v
	}
	o.witherSave(data)
	o.saveActor(e, data)
	o.saveLinks(data)
	o.saveMobState(data)
	o.saveEquipment(data)
	o.saveMobItems(data)
	data[nbtkey.Attributes] = o.saveAttributes(prevAttrs)
	o.saveBreeding(data)
	o.saveTrades(data)
	o.saveDweller(data)
	o.saveHome(data)
	o.savePortalArrival(data)
	saveLimitedLife(data, o.m.Lifespan())
	if o.stand != nil {
		o.saveArmorStand(data)
	}
	o.saveKeys = len(data)
	return chunk.Entity{ID: e.UniqueID(), Data: data}, true
}

// saveActor writes BDS's fields: ID, place, motion, name and dimension.
func (o *Mob) saveActor(e *world.Entity, data map[string]any) {
	pos := e.Position()
	pitch, yaw, _, _ := o.m.Rotation()
	vel := o.m.Body().Vel
	data[nbtkey.UniqueID] = e.UniqueID()
	data[nbtkey.Pos] = []float32{pos[0], pos[1], pos[2]}
	data[nbtkey.Rotation] = []float32{yaw, pitch}
	data[nbtkey.Motion] = []float32{vel.X, vel.Y, vel.Z}
	if name := o.m.NameTag(); name != "" {
		data[nbtkey.CustomName] = name
	} else {
		delete(data, nbtkey.CustomName)
	}
	data[mobKeyCustomNameVisible] = boolByte(o.m.Flags().Has(mob.FlagAlwaysShowName))
	data[nbtkey.OnGround] = boolByte(o.m.Body().OnGround)
	data[actorKeyIsGlobal] = boolByte(o.isGlobal())
	if _, ok := data[nbtkey.FallDistance]; !ok {
		data[nbtkey.FallDistance] = float32(0)
	}
	if r := e.Region(); r != nil {
		data["LastDimensionId"] = o.s.dimensionID(r.Dimension())
	}
}

// The rider links BDS saves on a vehicle and reads back on load: LinksTag, one compound per rider in seat order, with the
// rider's unique ID and its seat index (0 is the driver); none when nobody rides.
const (
	mobKeyLinks    = "LinksTag"
	mobKeyLinkID   = "entityID"
	mobKeyLinkSeat = "linkID"
)

// saveLinks writes the mob's riders.
func (o *Mob) saveLinks(data map[string]any) {
	riders := slices.Clone(o.m.SavedRiders())
	// Riders out of the game keep their link, after those riding now.
	o.awayIDs = slices.DeleteFunc(o.awayIDs, func(id int64) bool { return slices.Contains(riders, behavior.ID(id)) })
	for _, id := range o.awayIDs {
		riders = append(riders, behavior.ID(id))
	}
	if len(riders) == 0 {
		delete(data, mobKeyLinks)
		return
	}
	links := make([]any, 0, len(riders))
	for i, id := range riders {
		links = append(links, map[string]any{mobKeyLinkID: int64(id), mobKeyLinkSeat: int32(i)}) //nolint:gosec // few seats
	}
	data[mobKeyLinks] = links
}

// loadLinks gives the mob back the riders it was saved with.
func (o *Mob) loadLinks(data map[string]any) {
	links, _ := data[mobKeyLinks].([]any)
	if len(links) == 0 {
		return
	}
	ids := make([]behavior.ID, 0, len(links))
	for _, l := range links {
		c, _ := l.(map[string]any)
		if id, ok := c[mobKeyLinkID].(int64); ok {
			ids = append(ids, behavior.ID(id))
			// A player among them finds its seat when it joins.
			o.awayIDs = append(o.awayIDs, id)
		}
	}
	o.m.LoadRiders(ids)
}

// saveMobState writes the mob's flag bytes, actor data values, persistence, fire, air,
// spawn facts and target.
func (o *Mob) saveMobState(data map[string]any) {
	f := o.m.Flags()
	for _, k := range mobFlagKeys {
		data[k.key] = boolByte(f.Has(k.flag))
	}
	for _, k := range mobDataKeys {
		data[k.key] = o.dataValue(k.data, k.asByt)
	}
	if n, ok := o.m.IntData(protocol.EntityDataKeyGoatHornCount); ok {
		data[mobKeyHorns] = n
	}
	if o.m.Type() == entityname.Bat {
		data[mobKeyBat] = boolByte(f.Has(behavior.FlagResting))
	}
	if o.m.Type() == entityname.Vex {
		data["SpawnedByNight"] = boolByte(o.surface)
		delete(data, "ItemInHand")
		if !o.items.stacks[mob.EquipMainhand].Empty() {
			data["ItemInHand"] = o.slotNBT(mob.EquipMainhand)
		}
	}
	if face, pos, attached, peek, ok := o.m.ShulkerSave(); ok {
		data["AttachFace"] = face
		data["Peek"] = uint8(peek) //nolint:gosec // peek is 0 to 100
		if attached {
			data["AttachPos"] = []int32{pos.X, pos.Y, pos.Z}
		}
	}
	data[nbtkey.Persistent] = boolByte(o.m.Persistent())
	data[mobKeyFire] = int16(min(o.m.FireTicks(), math.MaxInt16)) //nolint:gosec // clamped
	air, _ := o.m.Air()
	data["Air"] = air
	data[mobKeyDead] = uint8(0)
	data[mobKeySurface] = boolByte(o.surface)
	data[mobKeyNaturalSpawn] = boolByte(o.naturalSpawn)
	data[mobKeyTarget] = int64(o.m.Target())
	data[mobKeyOwner] = int64(o.m.Owner())
	o.saveEffects(data)
	o.saveProperties(data)
}

// saveEquipment writes the mob's hands and armour in BDS's lists.
func (o *Mob) saveEquipment(data map[string]any) {
	data[nbtkey.Mainhand] = []any{o.slotNBT(mob.EquipMainhand)}
	data[nbtkey.Offhand] = []any{o.slotNBT(mob.EquipOffhand)}
	armour := make([]any, 0, 5)
	for _, slot := range []int{mob.EquipHead, mob.EquipChest, mob.EquipLegs, mob.EquipFeet, mob.EquipBody} {
		armour = append(armour, o.slotNBT(slot))
	}
	data[nbtkey.Armor] = armour
}

// itemKeyPickedUp is the saved item's flag for an item a mob picked up. BDS keeps it on
// the stack itself, so a picked-up item still always drops after a reload.
const itemKeyPickedUp = "WasPickedUp"

// slotNBT is a slot's item as saved, its WasPickedUp set from the slot's picked flag.
func (o *Mob) slotNBT(slot int) map[string]any {
	m := o.items.stacks[slot].nbt(0, false)
	if !o.items.stacks[slot].Empty() {
		m[itemKeyPickedUp] = boolByte(o.items.picked[slot])
	}
	return m
}

// loadedPicked reads a saved item's WasPickedUp.
func loadedPicked(m map[string]any) bool {
	v, _ := m[itemKeyPickedUp].(uint8)
	return v != 0
}

// dataValue is one of the mob's actor data values for its save, 0 when its components wrote
// none.
func (o *Mob) dataValue(key uint32, asByte bool) any {
	var n int32
	for _, d := range o.m.ActorData() {
		if uint32(d.Key) != key { //nolint:gosec // actor data keys are small
			continue
		}
		switch v := d.Value.(type) {
		case int32:
			n = v
		case int64:
			n = int32(v) //nolint:gosec // actor data ints
		case uint8:
			n = int32(v)
		}
	}
	if asByte {
		return uint8(n) //nolint:gosec // colours are 0 to 15
	}
	return n
}

// saveAttributes writes the mob's attributes over the saved attribute list, keeping the
// others it holds: the attribute instances (luck, health, knockback resistance, movement,
// follow range, with their saved modifiers) as BDS writes them, then absorption and horse
// jump strength.
func (o *Mob) saveAttributes(prev any) []any {
	if l, ok := prev.([]any); ok && !o.m.Read() {
		// A mob saved before its first tick (loaded, but outside every simulation zone) still
		// has the default health of 10: its saved attributes are kept as they were.
		return l
	}
	names := mob.InstanceNames()
	out := make([]any, 0, len(names)+2)
	for _, name := range names {
		if a := o.m.AttributeInstance(name); a != nil {
			out = append(out, attributeEntry(a))
		}
	}
	out = append(out, map[string]any{
		nbtkey.Name: attrAbsorptionName, nbtkey.Base: float32(0), nbtkey.Current: o.absorption, nbtkey.Max: float32(mobAbsorptionMax),
		nbtkey.Min: float32(0), nbtkey.DefaultMax: float32(mobAbsorptionMax), nbtkey.DefaultMin: float32(0),
	})
	if v, mx, ok := o.m.JumpStrength(); ok {
		out = append(out, map[string]any{
			nbtkey.Name: attrJumpName, nbtkey.Base: v, nbtkey.Current: v, nbtkey.Max: mx,
			nbtkey.Min: float32(0), nbtkey.DefaultMax: mx, nbtkey.DefaultMin: float32(0),
		})
	}
	if l, ok := prev.([]any); ok {
		for _, a := range l {
			if m, ok := a.(map[string]any); ok && !ownAttribute(m[nbtkey.Name]) {
				out = append(out, a)
			}
		}
	}
	return out
}

// loadMob brings back a saved mob of a type the mob runtime runs. False leaves the data in
// the chunk for a later run that knows the type.
func (s *Host) loadMob(r *world.Region, at mcdb.ChunkPos, saved chunk.Entity, typ string) bool {
	if dead, _ := saved.Data[mobKeyDead].(uint8); dead != 0 {
		// BDS drops a dead actor's save: nothing comes back.
		return true
	}
	o, feet, rot, ok := s.restoreMob(saved, typ)
	if !ok {
		return false
	}
	o.shownOnce = true
	o.entity = r.AddLoadedEntity(at, o.config(feet, rot))
	return true
}

// restoreMob makes a saved mob of a type the mob runtime runs, not yet in the world, with
// where its feet are and how it faces. False when the save has no position or the type is
// unknown.
func (s *Host) restoreMob(saved chunk.Entity, typ string) (*Mob, mgl32.Vec3, world.Rotation, bool) {
	pos, ok := floats(saved.Data[nbtkey.Pos])
	if !ok || len(pos) != 3 {
		return nil, mgl32.Vec3{}, world.Rotation{}, false
	}
	var yaw, pitch float32
	if v, isList := floats(saved.Data[nbtkey.Rotation]); isList && len(v) == 2 {
		yaw, pitch = v[0], v[1]
	}
	feet := mgl32.Vec3{pos[0], pos[1], pos[2]}
	o, ok := s.newMobID(saved.ID, typ, feet, yaw, definition.InitLoaded, "")
	if !ok {
		return nil, mgl32.Vec3{}, world.Rotation{}, false
	}
	o.saved = maps.Clone(saved.Data)
	o.m.Restore(restoreBucketData(saved.Data))
	o.loadProperties(saved.Data)
	o.loadPortalArrival(saved.Data)
	o.m.SetRotation(yaw, pitch)
	if v, isList := floats(saved.Data[nbtkey.Motion]); isList && len(v) == 3 {
		o.m.SetVelocity(behavior.Vec3{X: v[0], Y: v[1], Z: v[2]})
	}
	if fire, _ := saved.Data[mobKeyFire].(int16); fire > 0 {
		o.m.SetFireTicks(int32(fire))
	}
	if p, _ := saved.Data[nbtkey.Persistent].(uint8); p != 0 {
		o.m.SetPersistent()
	}
	o.global = savedGlobal(saved.Data)
	if name, _ := saved.Data[nbtkey.CustomName].(string); name != "" {
		o.m.SetNameTag(name)
	}
	if v, _ := saved.Data[mobKeyCustomNameVisible].(uint8); v != 0 {
		o.m.SetNameVisible(true)
	}
	for _, k := range mobFlagKeys {
		if b, _ := saved.Data[k.key].(uint8); b != 0 {
			o.m.SetFlag(k.flag, true)
		}
	}
	if c, has := saved.Data["Color"].(uint8); has {
		o.m.RestoreColor(int32(c))
	}
	// An inherited coat differs from the definition's, so the saved one wins.
	if v, has := saved.Data[nbtkey.Variant].(int32); has {
		o.m.RestoreIntData(protocol.EntityDataKeyVariant, v)
	}
	if v, has := saved.Data[nbtkey.MarkVariant].(int32); has {
		o.m.RestoreIntData(protocol.EntityDataKeyMarkVariant, v)
	}
	if o.m.IsShulker() {
		face, _ := saved.Data["AttachFace"].(uint8)
		peek, _ := saved.Data["Peek"].(uint8)
		pos, hasPos := savedBlockPos(saved.Data["AttachPos"])
		o.m.RestoreShulker(face, pos, hasPos, int32(peek))
	}
	for _, k := range [...]struct {
		key  string
		data int
	}{{"Strength", protocol.EntityDataKeyStrength}, {"StrengthMax", protocol.EntityDataKeyStrengthMax}} {
		if v, has := saved.Data[k.key].(int32); has {
			o.m.RestoreIntData(k.data, v)
		}
	}
	if o.m.Type() == entityname.Bat {
		v, _ := saved.Data[mobKeyBat].(uint8)
		o.m.SetFlag(behavior.FlagResting, v != 0)
	}
	if n, has := saved.Data[mobKeyHorns].(int32); has {
		o.m.RestoreIntData(protocol.EntityDataKeyGoatHornCount, n)
	}
	if id, has := saved.Data[mobKeyOwner].(int64); has && behavior.ID(id) != behavior.NoID {
		o.m.SetOwner(behavior.ID(id))
	}
	o.loadLinks(saved.Data)
	o.loadEquipment(saved.Data)
	o.loadCarriedBlock(saved.Data)
	o.loadMobItems(saved.Data)
	o.loadEffects(saved.Data)
	o.absorption = savedAbsorption(saved.Data[nbtkey.Attributes])
	o.loadRolled(saved.Data[nbtkey.Attributes])
	o.loadInstances(saved.Data[nbtkey.Attributes])
	if o.stand != nil {
		o.loadArmorStand(saved.Data)
	}
	o.loadBreeding(saved.Data)
	o.loadTrades(saved.Data)
	o.loadDweller(saved.Data)
	surface, _ := saved.Data[mobKeySurface].(uint8)
	natural, _ := saved.Data[mobKeyNaturalSpawn].(uint8)
	o.surface, o.naturalSpawn = surface != 0, natural != 0
	rot := world.Rotation{Yaw: yaw, Pitch: pitch, HeadYaw: yaw}
	o.moves.start(feet, rot, actorMoveDropped, actorMoveFar)
	o.moves.head = true
	o.loadHome(saved.Data)
	o.m.SetLifespan(loadLimitedLife(saved.Data))
	if o.isWither() {
		// Restore the phase before the first viewer snapshots flags and attributes.
		o.wither = o.newWither()
		o.witherLoad()
	}
	return o, feet, rot, true
}

// loadEquipment puts back the saved hands and armour.
func (o *Mob) loadEquipment(data map[string]any) {
	first := func(key string) (ItemStack, bool) {
		l, _ := data[key].([]any)
		if len(l) == 0 {
			return ItemStack{}, false
		}
		m, _ := l[0].(map[string]any)
		it := itemFromNBT(m)
		o.s.offload(it)
		return it, loadedPicked(m)
	}
	if it, picked := first(nbtkey.Mainhand); !it.Empty() {
		o.setItem(mob.EquipMainhand, it)
		o.items.picked[mob.EquipMainhand] = picked
	}
	if it, picked := first(nbtkey.Offhand); !it.Empty() {
		o.setItem(mob.EquipOffhand, it)
		o.items.picked[mob.EquipOffhand] = picked
	}
	armour, _ := data[nbtkey.Armor].([]any)
	for i, slot := range []int{mob.EquipHead, mob.EquipChest, mob.EquipLegs, mob.EquipFeet, mob.EquipBody} {
		if i >= len(armour) {
			break
		}
		m, _ := armour[i].(map[string]any)
		if it := itemFromNBT(m); !it.Empty() {
			o.s.offload(it)
			o.setItem(slot, it)
			o.items.picked[slot] = loadedPicked(m)
		}
	}
}

// mobKeyCarriedBlock is the old enderman save's carried block, a block compound.
const mobKeyCarriedBlock = "carriedBlock"

// loadCarriedBlock matches BDS: an enderman saved with the old carriedBlock compound
// holds that block as its main hand item, replacing what was there, and the key is not written
// again. The older numeric carried/carriedData pair (worlds before 1.13) is not read: Helix
// has no numeric block ID table, as it cannot load those worlds' chunks either.
func (o *Mob) loadCarriedBlock(data map[string]any) {
	b, ok := data[mobKeyCarriedBlock].(map[string]any)
	if !ok || o.m.Type() != entityname.Enderman {
		return
	}
	delete(o.saved, mobKeyCarriedBlock)
	name, _ := b[nbtkey.BlockName].(string)
	states, _ := b[nbtkey.States].(map[string]any)
	id, ok := o.s.reg.Blocks.StateID(name, states)
	if !ok || id == o.s.reg.Blocks.Air() {
		return
	}
	it := o.s.BlockItem(behavior.Block{Name: o.s.reg.Blocks.Name(id), Data: id})
	o.setItem(mob.EquipMainhand, realStack(it))
}

// The age, breeding and leash fields BDS saves: minecraft:ageable's Age (never above 0) and
// GrowthPaused, minecraft:breedable's InLove, LoveCause and BreedCooldown, written while the
// mob has the component, and the actor's LeasherID, the holder's unique ID, -1 for none.
const (
	mobKeyGrowthPaused = "GrowthPaused"
	mobKeyInLove       = "InLove"
	mobKeyLoveCause    = "LoveCause"
	mobKeyBreedCool    = "BreedCooldown"
	mobKeyLeasher      = "LeasherID"
	// GeneticsComponent's genes, in the definition's order.
	mobKeyGenes        = "GeneArray"
	mobKeyMainAllele   = "MainAllele"
	mobKeyHiddenAllele = "HiddenAllele"
)

func (o *Mob) saveBreeding(data map[string]any) {
	st := o.m.SaveState()
	if st.HasAge {
		data[nbtkey.Age] = st.Age
		data[mobKeyGrowthPaused] = boolByte(st.GrowthPaused)
	} else {
		delete(data, nbtkey.Age)
		delete(data, mobKeyGrowthPaused)
	}
	if st.HasBreed {
		data[mobKeyInLove] = st.InLove
		data[mobKeyLoveCause] = st.LoveCause
		data[mobKeyBreedCool] = st.Cooldown
	} else {
		delete(data, mobKeyInLove)
		delete(data, mobKeyLoveCause)
		delete(data, mobKeyBreedCool)
	}
	data[mobKeyLeasher] = int64(o.m.LeashHolder())
	saveAnger(data, st)
	saveGenes(data, st)
	o.saveTrust(data)
	o.saveCaptainAndElder(data)
}

func (o *Mob) loadBreeding(data map[string]any) {
	var st mob.SavedState
	st.Age, st.HasAge = data[nbtkey.Age].(int32)
	paused, _ := data[mobKeyGrowthPaused].(uint8)
	st.GrowthPaused = paused != 0
	st.InLove, st.HasBreed = data[mobKeyInLove].(int32)
	st.Cooldown, _ = data[mobKeyBreedCool].(int32)
	st.LoveCause, _ = data[mobKeyLoveCause].(int64)
	if !st.HasBreed {
		st.LoveCause = int64(behavior.NoID)
	}
	st.Nuisances, st.HasAnger = loadAnger(data)
	st.Genes = loadGenes(data)
	o.m.RestoreState(st)
	o.loadTrust(data)
	o.loadCaptainAndElder(data)
	if id, ok := data[mobKeyLeasher].(int64); ok && behavior.ID(id) != behavior.NoID {
		o.m.SetLeashHolder(behavior.ID(id))
	}
}

// The item component fields BDS saves: Actor's canPickupItems and hasSetCanPickupItems
// (addAdditionalSaveData), the spawn roll pickup_based_on_chance reads,
// and the minecraft:inventory container as ChestItems, each stack with its Slot.
const (
	mobKeyCanPickUp    = "canPickupItems"
	mobKeyCanPickUpSet = "hasSetCanPickupItems"
	mobKeyChestItems   = "ChestItems"
)

// saveMobItems writes the pick-up roll and the inventory.
func (o *Mob) saveMobItems(data map[string]any) {
	can, set := o.m.PickUpLoot()
	data[mobKeyCanPickUp] = boolByte(can)
	data[mobKeyCanPickUpSet] = boolByte(set)
	inv := o.m.Inventory()
	if inv == nil {
		return
	}
	list := make([]any, 0, len(inv))
	for k, it := range inv {
		if st := realStack(it); !st.Empty() {
			list = append(list, st.nbt(k, true))
		}
	}
	data[mobKeyChestItems] = list
}

// loadMobItems puts back the pick-up roll and the inventory.
func (o *Mob) loadMobItems(data map[string]any) {
	can, _ := data[mobKeyCanPickUp].(uint8)
	set, _ := data[mobKeyCanPickUpSet].(uint8)
	o.m.SetPickUpLoot(can != 0, set != 0)
	list, _ := data[mobKeyChestItems].([]any)
	if len(list) == 0 {
		return
	}
	var slots []behavior.Item
	for _, e := range list {
		m, _ := e.(map[string]any)
		slot, _ := m[nbtkey.Slot].(uint8)
		it := itemFromNBT(m)
		if it.Empty() || int(slot) >= maxMobInventory {
			continue
		}
		o.s.offload(it)
		for len(slots) <= int(slot) {
			slots = append(slots, behavior.Item{})
		}
		slots[slot] = mobItem(o.s.freshStack(it))
	}
	o.m.SetInventory(slots)
}

// maxMobInventory bounds the slot numbers a save may name.
const maxMobInventory = 256

// The anger_level and trust keys BDS 1.26.60 saves: AngerLevelComponent's "Nuisances", a
// list of ActorId, Anger and Priority (save, load), and TrustComponent's
// TrustedPlayersAmount and TrustedPlayer<n> (save, load).
const (
	mobKeyNuisances     = "Nuisances"
	mobKeyNuisanceID    = "ActorId"
	mobKeyNuisanceAnger = "Anger"
	mobKeyNuisancePrio  = "Priority"
	mobKeyTrustedAmount = "TrustedPlayersAmount"
	mobKeyTrustedPrefix = "TrustedPlayer"
	// mobKeyCaptain matches BDS 1.26.60, written only when set; mobKeyElder is a
	// guardian's elder flag.
	mobKeyCaptain = "TargetCaptainID"
	mobKeyElder   = "Elder"
)

// mobKeySpawnedByNight is the enderman's saved surface-mob flag.
const mobKeySpawnedByNight = "SpawnedByNight"

// saveCaptainAndElder writes the follow_target_captain leader and a guardian's elder flag.
func (o *Mob) saveCaptainAndElder(data map[string]any) {
	if id := o.m.TargetLeader(); id != behavior.NoID {
		data[mobKeyCaptain] = int64(id)
	} else {
		delete(data, mobKeyCaptain)
	}
	if _, ok := data[mobKeySpawnedByNight]; !ok && o.m.Type() == entityname.Enderman {
		// BDS's enderman always writes its surface-mob flag, false from its constructor;
		// a loaded one keeps the value it came with.
		data[mobKeySpawnedByNight] = uint8(0)
	}
	if t := o.m.Type(); t == entityname.Guardian || t == entityname.ElderGuardian {
		var elder uint8
		if o.m.Flag(behavior.FlagElder) {
			elder = 1
		}
		data[mobKeyElder] = elder
	}
}

// loadCaptainAndElder reads them back.
func (o *Mob) loadCaptainAndElder(data map[string]any) {
	if id, ok := data[mobKeyCaptain].(int64); ok {
		o.m.SetTargetLeader(behavior.ID(id))
	}
	if elder, ok := data[mobKeyElder].(uint8); ok && elder != 0 {
		o.m.SetFlag(behavior.FlagElder, true)
	}
}

// saveAnger writes the suspects while the mob has anger_level.
func saveAnger(data map[string]any, st mob.SavedState) {
	if !st.HasAnger {
		delete(data, mobKeyNuisances)
		return
	}
	list := make([]any, 0, len(st.Nuisances))
	for _, n := range st.Nuisances {
		prio := uint8(0)
		if n.Priority {
			prio = 1
		}
		list = append(list, map[string]any{mobKeyNuisanceID: int64(n.ID), mobKeyNuisanceAnger: n.Anger, mobKeyNuisancePrio: prio})
	}
	data[mobKeyNuisances] = list
}

// loadAnger reads the suspects; an entry needs ActorId and Anger, as BDS's load.
func loadAnger(data map[string]any) ([]state.Nuisance, bool) {
	raw, ok := data[mobKeyNuisances]
	if !ok {
		return nil, false
	}
	var out []state.Nuisance
	for _, e := range compoundList(raw) {
		id, okID := e[mobKeyNuisanceID].(int64)
		anger, okAnger := e[mobKeyNuisanceAnger].(int32)
		if !okID || !okAnger {
			continue
		}
		prio, _ := e[mobKeyNuisancePrio].(uint8)
		out = append(out, state.Nuisance{ID: behavior.ID(id), Anger: anger, Priority: prio != 0})
	}
	return out, true
}

// saveGenes writes the alleles while the mob has genetics.
func saveGenes(data map[string]any, st mob.SavedState) {
	if !st.HasGenes {
		delete(data, mobKeyGenes)
		return
	}
	list := make([]any, 0, len(st.Genes))
	for _, g := range st.Genes {
		list = append(list, map[string]any{mobKeyMainAllele: g.Main, mobKeyHiddenAllele: g.Hidden})
	}
	data[mobKeyGenes] = list
}

// loadGenes reads the alleles; a missing one is 0, as BDS's load.
func loadGenes(data map[string]any) []state.Alleles {
	genes := compoundList(data[mobKeyGenes])
	out := make([]state.Alleles, 0, len(genes))
	for _, e := range genes {
		hidden, _ := e[mobKeyHiddenAllele].(int32)
		main, _ := e[mobKeyMainAllele].(int32)
		out = append(out, state.Alleles{Main: main, Hidden: hidden})
	}
	return out
}

// compoundList is an NBT list of compounds as the decoder gives it.
func compoundList(raw any) []map[string]any {
	switch l := raw.(type) {
	case []map[string]any:
		return l
	case []any:
		out := make([]map[string]any, 0, len(l))
		for _, e := range l {
			if c, ok := e.(map[string]any); ok {
				out = append(out, c)
			}
		}
		return out
	}
	return nil
}

// saveTrust writes the trusted players while the mob has minecraft:trust.
func (o *Mob) saveTrust(data map[string]any) {
	if n, ok := data[mobKeyTrustedAmount].(int32); ok {
		for i := range n {
			delete(data, mobKeyTrustedPrefix+strconv.Itoa(int(i)))
		}
	}
	delete(data, mobKeyTrustedAmount)
	ids, ok := o.m.SavedTrust()
	if !ok {
		return
	}
	data[mobKeyTrustedAmount] = int32(len(ids)) //nolint:gosec // a trusted set is small
	for i, id := range ids {
		data[mobKeyTrustedPrefix+strconv.Itoa(i)] = int64(id)
	}
}

// loadTrust reads the trusted players; entries missing are skipped, as BDS's load.
func (o *Mob) loadTrust(data map[string]any) {
	n, ok := data[mobKeyTrustedAmount].(int32)
	if !ok {
		return
	}
	for i := range n {
		if id, ok := data[mobKeyTrustedPrefix+strconv.Itoa(int(i))].(int64); ok {
			o.m.Trust(behavior.ID(id))
		}
	}
}

// attrAbsorptionName is the absorption attribute's saved name.
const attrAbsorptionName = "minecraft:absorption"

// savedAbsorption is the current absorption in a saved attribute list, 0 for none.
// The attribute names a mob's save writes itself.
const attrJumpName = "minecraft:horse.jump_strength"

// ownAttribute reports an attribute saveAttributes writes itself.
func ownAttribute(name any) bool {
	if name == attrAbsorptionName || name == attrJumpName {
		return true
	}
	s, _ := name.(string)
	return slices.Contains(mob.InstanceNames(), s)
}

// loadInstances puts back the saved attribute instances: luck, follow range and knockback
// resistance whole (their bases come again from the mob's components when it first reads
// them), and the saved modifiers of health and movement, whose values Restore and the rolls
// bring back.
func (o *Mob) loadInstances(list any) {
	for _, name := range mob.InstanceNames() {
		a := o.m.AttributeInstance(name)
		m, ok := savedEntry(list, name)
		if a == nil || !ok {
			continue
		}
		s := savedAttribute(m)
		if name == attrHealthName || name == attrMovementName {
			s = attribute.Saved{Modifiers: s.Modifiers}
		}
		if name == attrMovementName {
			// Freezing and boosting come back from the mob's own state, not the save.
			s.Modifiers = slices.DeleteFunc(s.Modifiers, func(m attribute.Modifier) bool { return mob.Rebuilt(m.ID) })
		}
		a.Restore(s)
	}
}

// loadRolled puts back the saved base movement speed and horse jump strength, so a loaded
// mob keeps what it rolled when it spawned.
func (o *Mob) loadRolled(list any) {
	l, _ := list.([]any)
	for _, a := range l {
		m, ok := a.(map[string]any)
		if !ok || m[nbtkey.Name] != attrMovementName && m[nbtkey.Name] != attrJumpName {
			continue
		}
		if v, ok := m[nbtkey.Base].(float32); ok && v >= 0 {
			name, _ := m[nbtkey.Name].(string)
			o.m.RestoreAttribute(name, v)
		}
	}
}

func savedAbsorption(list any) float32 {
	l, _ := list.([]any)
	for _, a := range l {
		if m, ok := a.(map[string]any); ok && m[nbtkey.Name] == attrAbsorptionName {
			v, _ := m[nbtkey.Current].(float32)
			return min(max(v, 0), mobAbsorptionMax)
		}
	}
	return 0
}

// The minecraft:home save keys: HomePos, three floats read back floored, and HomeDimensionId.
const (
	mobKeyHomePos = "HomePos"
	mobKeyHomeDim = "HomeDimensionId"
)

// saveHome writes the mob's home, as BDS saves minecraft:home: a bee keeps its hive.
func (o *Mob) saveHome(data map[string]any) {
	p, dim, ok := o.m.HomeAt()
	if !ok {
		delete(data, mobKeyHomePos)
		delete(data, mobKeyHomeDim)
		return
	}
	data[mobKeyHomePos] = []float32{float32(p.X), float32(p.Y), float32(p.Z)}
	data[mobKeyHomeDim] = int32(dim) //nolint:gosec // dimension IDs are small
}

// loadHome reads the home back, the position floored as BDS reads it.
func (o *Mob) loadHome(data map[string]any) {
	v, ok := floats(data[mobKeyHomePos])
	if !ok || len(v) != 3 {
		return
	}
	dim, _ := data[mobKeyHomeDim].(int32)
	floor := func(f float32) int32 { return int32(math.Floor(float64(f))) }
	o.m.SetHomeAt(behavior.Pos{X: floor(v[0]), Y: floor(v[1]), Z: floor(v[2])}, int(dim))
}

// savedBlockPos reads a list of three ints, as a shulker's AttachPos is saved.
func savedBlockPos(v any) (behavior.Pos, bool) {
	var xyz [3]int32
	switch l := v.(type) {
	case []int32:
		if len(l) != 3 {
			return behavior.Pos{}, false
		}
		copy(xyz[:], l)
	case []any:
		if len(l) != 3 {
			return behavior.Pos{}, false
		}
		for i, e := range l {
			n, ok := e.(int32)
			if !ok {
				return behavior.Pos{}, false
			}
			xyz[i] = n
		}
	default:
		return behavior.Pos{}, false
	}
	return behavior.Pos{X: xyz[0], Y: xyz[1], Z: xyz[2]}, true
}
