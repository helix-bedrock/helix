package player

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/componentname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// What a fishing hook waits for, catches and costs, as on BDS 1.26.70.
const (
	// The fish. Lure time: hookLureBase + nextInt(hookLureRand) - hookLurePerLevel per
	// level of Lure, a quarter with water animals within hookLureCrowd, at least one, in
	// seconds. Then the fish comes for nextInt(hookComeRand) + hookComeBase ticks, and bites
	// for nextInt(hookBiteRand) + hookBiteBase.
	hookLureBase     = 5
	hookLureRand     = 25
	hookLurePerLevel = 5
	hookLureCrowd    = 8
	hookLureCrowdCut = 0.25
	hookComeBase     = 20
	hookComeRand     = 60
	hookBiteBase     = 10
	hookBiteRand     = 20
	// hookAngleStep is the gaussian turn of the coming fish each tick; hookFishStep how far
	// off each tick left puts it.
	hookAngleStep = 0.001953125
	hookFishStep  = 0.1
	// hookBiteDip is how far the hook drops when a fish bites; hookNibble scales the
	// random dip while it bites.
	hookBiteDip = 0.5
	hookNibble  = 0.5
	// Lure speed: hookRainChance and hookOceanChance to fish twice as fast,
	// hookSkyChance to fish slower where the sky is not seen.
	hookOceanChance = 0.25
	hookRainChance  = 0.25
	hookSkyChance   = 0.5
	// Tease bubbles: from hookTeaseBase more likely as the lure time runs out.
	hookTeaseBase = 0.15
	hookTeaseFar  = 25
	hookTeaseMore = 35

	// hookPullScale is what retrieving pulls with, toward hookPullAbove over the angler's
	// head.
	hookPullScale = 0.1
	hookPullAbove = 1
	// What reeling in costs the rod: an entity, a catch, the hook in the ground.
	hookWearEntity = 3
	hookWearCatch  = 1
	hookWearGround = 2
	// hookCatchXP is the most experience a catch gives, at least one; hookXPAhead how far
	// in front of the angler's body the orbs appear.
	hookCatchXP    = 5
	hookXPAhead    = 0.5
	hookCatchDelay = mobDropDelay

	// The biome tags fishing reads.
	biomeTagOcean  = mob.BiomeTagOcean
	biomeTagJungle = "jungle"
	// hookJungleGroup is the definition's group for a hook cast in a jungle.
	hookJungleGroup = "loot_jungle"
)

// FishCatchEvent is a player reeling in while a fish bites: Items are thrown to the player,
// Experience appears in orbs in front of it, once per item as BDS does. Change them, or
// cancel for no catch. Runs: owner of the region.
type FishCatchEvent struct {
	Cancellable
	Player     *Player
	Hook       *FishingHook
	Items      []ItemStack
	Experience []int32
}

// OnFishCatch adds a listener for catches.
func OnFishCatch(s *Setup, fn func(e *FishCatchEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.fishCatchEv, fn, p, opts...)
}

// hookLoot is the minecraft:loot part of the hook's definition this reads.
type hookLoot struct {
	Entity struct {
		Components map[string]json.RawMessage            `json:"components"`
		Groups     map[string]map[string]json.RawMessage `json:"component_groups"`
	} `json:"minecraft:entity"`
}

// hookTable is the hook's loot table from its definition: its own, or its jungle group's
// when cast in a jungle biome, as its entity_spawned event adds.
func (s *Host) hookTable(r *world.Region, at mgl32.Vec3) string {
	t, ok := s.reg.EntityTypes.ByName(entityname.FishingHook)
	if !ok {
		return ""
	}
	var d hookLoot
	if json.Unmarshal(t.Definition, &d) != nil {
		return ""
	}
	raw := d.Entity.Components[componentname.Loot]
	if s.biomeHasTag(r, world.BlockAt(at), biomeTagJungle) {
		if g, has := d.Entity.Groups[hookJungleGroup][componentname.Loot]; has {
			raw = g
		}
	}
	var c struct {
		Table string `json:"table"`
	}
	if json.Unmarshal(raw, &c) != nil {
		return ""
	}
	return c.Table
}

// biomeHasTag reports whether the biome at pos has tag.
func (s *Host) biomeHasTag(r *world.Region, pos cube.Pos, tag string) bool {
	id, ok := r.Biome(pos)
	if !ok {
		return false
	}
	b, ok := s.reg.Biomes.ByID(id)
	return ok && slices.Contains(b.Tags, tag)
}

// lureSpeedAt is how fast the fish come this tick: one, two by chance in an ocean or in
// rain, one less by chance where the sky is not seen.
func (h *FishingHook) lureSpeedAt(r *world.Region, pos mgl32.Vec3) int32 {
	at := world.BlockAt(pos)
	speed := int32(1)
	if rand.Float32() < hookOceanChance && h.s.biomeHasTag(r, at, biomeTagOcean) { //nolint:gosec // gameplay randomness
		speed = 2
	}
	up := at.Add(cube.Pos{0, 1, 0})
	if rand.Float32() < hookRainChance && h.s.inRain(r, mgl32.Vec3{float32(up[0]), float32(up[1]), float32(up[2])}) { //nolint:gosec // gameplay randomness
		speed = 2
	}
	if rand.Float32() < hookSkyChance { //nolint:gosec // gameplay randomness
		rng := r.Dimension().Range()
		if up[1] < rng.Max()+1 {
			if up[1] < rng.Min() {
				speed--
			} else if height, ok := r.Height(up[0], up[2]); ok && up[1] < height {
				speed--
			}
		}
	}
	return speed
}

// fish is BDS's fish in water (_updateServer inlined): a bite counting down, the fish
// coming with its trail of bubbles, the lure time with its teasing bubbles, or a new lure
// time.
func (h *FishingHook) fish(r *world.Region, pos mgl32.Vec3) {
	if h.biting > 0 {
		h.biting--
		if h.biting == 0 {
			h.untilHooked, h.untilLured = 0, 0
		}
		h.vel[1] -= rand.Float32() * rand.Float32() * rand.Float32() * hookNibble //nolint:gosec // gameplay randomness
		return
	}
	h.lureSpeed = h.lureSpeedAt(r, pos)
	switch {
	case h.untilHooked > 0:
		h.fishComing(r, pos)
	case h.untilLured > 0:
		h.lureTease(pos)
	default:
		h.newLureTime(r, pos)
	}
}

// fishComing moves the fish on toward the hook with its trail of bubbles; once it
// arrives, it bites: the hook dips and splashes.
func (h *FishingHook) fishComing(r *world.Region, pos mgl32.Vec3) {
	rid := h.entity.RuntimeID()
	h.untilHooked -= h.lureSpeed
	if h.untilHooked > 0 {
		h.fishAngle += float32(rand.NormFloat64()) * hookAngleStep //nolint:gosec // gameplay randomness
		// BDS turns the angle to degrees, then takes the sine of that as radians.
		deg := h.fishAngle * radianToDegrees
		fx := float32(math.Sin(float64(deg))) * float32(h.untilHooked) * hookFishStep
		fz := float32(math.Cos(float64(deg))) * float32(h.untilHooked) * hookFishStep
		h.entity.Send(actorData(rid, protocol.EntityMetadata{
			protocol.EntityDataKeyFishX: fx, protocol.EntityDataKeyFishZ: fz, protocol.EntityDataKeyFishAngle: deg,
		}))
		at := cube.Pos{itemFloor(pos[0] + fx), itemFloor(pos[1]), itemFloor(pos[2] + fz)}
		if m, _ := liquid.MaterialAt(h.s.reg.Blocks, r, at); m == registry.MaterialWater {
			h.entity.Send(actorEvent(rid, packet.ActorEventFishhookFishPosition))
		}
		return
	}
	h.biting = rand.Int32N(hookBiteRand) + hookBiteBase //nolint:gosec // gameplay randomness
	h.entity.Send(actorEvent(rid, packet.ActorEventFishhookHookTime))
	// The event's own handling on the server: the hook dips and splashes.
	h.vel[1] -= hookBiteDip
	playSound(r, world.BlockAt(pos), soundEvent{name: packet.SoundEventSplash, pos: pos, extra: -1, entity: entityname.FishingHook}, nil)
}

// lureTease counts the lure time down, with teasing bubbles more likely as it runs out;
// when it ends a fish starts coming.
func (h *FishingHook) lureTease(pos mgl32.Vec3) {
	rid := h.entity.RuntimeID()
	h.untilLured -= h.lureSpeed
	chance := float32(hookTeaseBase)
	switch l := h.untilLured; {
	case l < 20:
		chance += float32(20-l) * 0.05
	case l < 40:
		chance += float32(40-l) * 0.02
	case l < 60:
		chance += float32(60-l) * 0.01
	}
	if chance > rand.Float32() { //nolint:gosec // gameplay randomness
		a := float64(rand.Float32()*360) * radianToDegrees  //nolint:gosec // gameplay randomness
		dist := rand.Float32()*hookTeaseMore + hookTeaseFar //nolint:gosec // gameplay randomness
		fx := float32(math.Sin(a))*dist*hookFishStep + pos[0]
		fz := float32(math.Cos(a))*dist*hookFishStep + pos[2]
		h.entity.Send(actorData(rid, protocol.EntityMetadata{protocol.EntityDataKeyFishX: fx, protocol.EntityDataKeyFishZ: fz}))
		h.entity.Send(actorEvent(rid, packet.ActorEventFishhookTease))
	}
	if h.untilLured <= 0 {
		h.fishAngle = rand.Float32() * 360                       //nolint:gosec // gameplay randomness
		h.untilHooked = rand.Int32N(hookComeRand) + hookComeBase //nolint:gosec // gameplay randomness
	}
}

// newLureTime picks the next lure time: shorter with Lure on the rod, cut when water
// animals crowd the hook.
func (h *FishingHook) newLureTime(r *world.Region, pos mgl32.Vec3) {
	lure := int32(0)
	if h.owner.inRegion(r) {
		lure = heldEnchant(h.owner.inventory.Held(), item.EnchantLure)
	}
	h.untilLured = hookLureBase - hookLurePerLevel*lure + rand.Int32N(hookLureRand) //nolint:gosec // gameplay randomness
	if h.waterAnimalsNear(r, pos) {
		h.untilLured = int32(math.Floor(float64(h.untilLured) * hookLureCrowdCut))
	}
	h.untilLured = 20 * max(h.untilLured, 1)
}

// waterAnimalsNear reports a water animal within hookLureCrowd of the hook's box.
func (h *FishingHook) waterAnimalsNear(r *world.Region, pos mgl32.Vec3) bool {
	lo, hi := h.box(pos)
	grow := mgl32.Vec3{hookLureCrowd, hookLureCrowd, hookLureCrowd}
	lo, hi = lo.Sub(grow), hi.Add(grow)
	h.found = r.AppendEntitiesIn(h.found[:0], lo[0], lo[2], hi[0], hi[2])
	for _, o := range h.found {
		m, ok := o.Owner().(*Mob)
		if !ok || m.Dead() || !slices.Contains(waterAnimals, m.Type()) {
			continue
		}
		at := o.Position()
		if at[1] >= lo[1] && at[1] <= hi[1] {
			return true
		}
	}
	return false
}

// pullPoint is where reeling in pulls toward: hookPullAbove over the angler's head attach
// point, as _pullCloser aims.
func (h *FishingHook) pullPoint() mgl32.Vec3 {
	return h.owner.AttachPos(AttachHead).Add(mgl32.Vec3{0, hookPullAbove, 0})
}

// retrieve matches BDS: a hooked entity is pulled to the angler, a
// biting fish is caught, and the hook goes. It returns what the rod wears by.
func (h *FishingHook) retrieve(r *world.Region) int32 {
	var wear int32
	owned := h.owner != nil && h.owner.entity != nil
	switch {
	case h.target != nil && h.targetThere() && owned:
		h.target.Pull(h.pullPoint(), hookPullScale)
		wear = hookWearEntity
	case h.biting > 0 && owned:
		if h.catch(r) {
			wear = hookWearCatch
		}
	}
	h.biting = 0
	if h.inGround {
		wear = hookWearGround
	}
	h.remove()
	return wear
}

// catch rolls the hook's loot table with the angler's luck (Luck of the Sea and the luck
// attribute) and throws each item to the angler, with 1 to hookCatchXP experience for each
// in front of it, which needs the doMobLoot game rule. False if the hook has no table.
func (h *FishingHook) catch(r *world.Region) bool {
	s, p := h.s, h.owner
	if h.table == "" || s.entityLoot == nil || !s.entityLoot.Has(h.table) {
		return false
	}
	luck := float32(heldEnchant(p.inventory.Held(), item.EnchantLuckOfTheSea)) + p.attributes.get(attrLuck)
	c := s.lootContext(lootRandom{})
	c.Luck = luck
	ev := FishCatchEvent{Player: p, Hook: h}
	for _, d := range s.entityLoot.Roll(h.table, c, nil) {
		for _, it := range s.lootStacks(d) {
			ev.Items = append(ev.Items, it)
			ev.Experience = append(ev.Experience, rand.Int32N(hookCatchXP)+1) //nolint:gosec // gameplay randomness
		}
	}
	if g := s.game; g.fishCatchEv.Has() {
		g.fishCatchEv.fire(&ev)
		if ev.Cancelled() {
			return true
		}
	}
	at := h.entity.Position()
	to := h.pullPoint()
	orbs := p.AttachPos(AttachBody).Add(p.entity.Rotation().Direction().Mul(hookXPAhead))
	for i, it := range ev.Items {
		caught := s.newItem(s.freshStack(it), PullVelocity(at, to, hookPullScale), hookCatchDelay, 0)
		caught.fished = true
		s.placeItem(r, caught, at)
		if i < len(ev.Experience) && s.mobLoot() {
			s.SpawnExperience(r, orbs, ev.Experience[i])
		}
	}
	return true
}

// waterAnimals are BDS's WaterAnimal actor types (ActorType 0x2300) a crowd of which
// shortens the lure time.
var waterAnimals = []string{
	entityname.Cod, entityname.Salmon, entityname.Pufferfish, entityname.Tropicalfish,
	entityname.Squid, entityname.GlowSquid, entityname.Dolphin,
}
