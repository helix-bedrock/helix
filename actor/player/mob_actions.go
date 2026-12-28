package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/game/particle"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
)

// The engine side of the mob actions in actor/mob/actions.go: minecraft:teleport's trail and
// sounds, minecraft:spawn_entity's items and entities, the game events mobs post, and the
// Respiration their armour gives, as BDS 1.26.60 does them.

// The teleport trail's numbers.
const (
	teleportDirScale = 0.2
	teleportCount    = int32(128)
)

// The fields of a teleport's trail of particles: from where to where, how far they stray, their speed and number.
const (
	trailKeyStartx     = "Startx"
	trailKeyStarty     = "Starty"
	trailKeyStartz     = "Startz"
	trailKeyEndx       = "Endx"
	trailKeyEndy       = "Endy"
	trailKeyEndz       = "Endz"
	trailKeyVariationx = "Variationx"
	trailKeyVariationy = "Variationy"
	trailKeyDirScale   = "DirScale"
	trailKeyCount      = "Count"
)

// Teleported implements mob.TeleportHooks: the trail for those who see where the mob
// arrived, LevelEvent 1018 where it left, the teleport game event there, and 1018 again
// where it arrived unless it is silent.
func (m *Mob) Teleported(o *mob.Mob, from behavior.Vec3) {
	r := m.entity.Region()
	if r == nil {
		return
	}
	to := mglVec(o.Pos())
	start := mglVec(from)
	end := world.BlockAt(to)
	w, h := o.Size()
	if pk := particle.Generic(packet.LevelEventParticlesTeleportTrail, map[string]any{
		trailKeyStartx: start[0], trailKeyStarty: start[1], trailKeyStartz: start[2],
		trailKeyEndx: float32(end[0]) + 0.5, trailKeyEndy: float32(end[1]) + 0.5, trailKeyEndz: float32(end[2]) + 0.5,
		trailKeyVariationx: w, trailKeyVariationy: h, trailKeyDirScale: float32(teleportDirScale), trailKeyCount: teleportCount,
	}); pk != nil {
		r.Broadcast(end, pk, nil)
	}
	levelEvent(r, world.BlockAt(start), start, packet.LevelEventSoundEndermanTeleport, 0)
	m.s.postMobGameEvent(r, gameevent.Teleport, start, m)
	if !o.Flag(behavior.FlagSilent) {
		levelEvent(r, end, to, packet.LevelEventSoundEndermanTeleport, 0)
	}
}

// postMobGameEvent posts a game event a mob caused.
func (s *Host) postMobGameEvent(r *world.Region, id gameevent.ID, at mgl32.Vec3, src *Mob) {
	if s.vibrationIgnored(r, id, nil, 0, false) {
		return
	}
	r.PostGameEvent(world.GameEvent{ID: int32(id), Pos: at, Source: src})
}

// GameEvent implements mob.GameEventHooks.
func (m *Mob) GameEvent(_ *mob.Mob, name string, p behavior.Vec3) {
	r := m.entity.Region()
	id, ok := gameevent.ByName(name)
	if r == nil || !ok {
		return
	}
	m.s.postMobGameEvent(r, id, mglVec(p), m)
}

// SpawnItem implements mob.SpawnHooks: one of the item thrown out at the mob, with its 10
// tick pick-up delay.
func (m *Mob) SpawnItem(o *mob.Mob, item string) bool {
	r := m.entity.Region()
	if r == nil {
		return false
	}
	if _, ok := m.s.reg.Items.ByName(item); !ok {
		return false
	}
	m.s.spawnMobDrop(r, ItemStack{Name: item, Count: 1}, mglVec(o.Pos()))
	return true
}

// SpawnEntity implements mob.SpawnHooks as BDS's ActorSpawnHelper: born puts
// the newborn in the middle of the mob's block facing the mob's way, spawned at
// the mob with its rotation, summoned at the mob facing nowhere in particular.
// transformed is taken as spawned: its helper was not read.
func (m *Mob) SpawnEntity(o *mob.Mob, typ, event, method string) *mob.Mob {
	r := m.entity.Region()
	if r == nil {
		return nil
	}
	init, ev, ok := mob.SpawnInit(method, event)
	if !ok {
		return nil
	}
	pos := mglVec(o.Pos())
	_, yaw, _, _ := o.Rotation()
	switch method {
	case mob.SpawnBorn:
		pos = mgl32.Vec3{
			float32(math.Floor(float64(pos[0]))) + 0.5,
			float32(math.Floor(float64(pos[1]))) + 0.5,
			float32(math.Floor(float64(pos[2]))) + 0.5,
		}
	case mob.SpawnSummoned:
		yaw = 0
	}
	c, ok := m.s.newMob(typ, pos, yaw, init, ev)
	if !ok {
		return nil
	}
	reason := SpawnSummoned
	if o.Dead() {
		// Only a slime or a magma cube spawns as it dies: its split.
		reason = SpawnSplit
	}
	if !c.spawn(r, reason) {
		return nil
	}
	return c.m
}

// Respiration implements mob.ArmorEnchantHooks: the highest Respiration level of the armour
// the mob wears. Runs: the mob's think, reading only its own items.
func (m *Mob) Respiration(*mob.Mob) int32 {
	best := int32(0)
	for slot := mob.EquipHead; slot <= mob.EquipFeet; slot++ {
		for _, e := range m.items.stacks[slot].Enchants() {
			if e.ID == item.EnchantRespiration {
				best = max(best, int32(e.Level))
			}
		}
	}
	return best
}

var (
	_ mob.TeleportHooks     = (*Mob)(nil)
	_ mob.SpawnHooks        = (*Mob)(nil)
	_ mob.GameEventHooks    = (*Mob)(nil)
	_ mob.ArmorEnchantHooks = (*Mob)(nil)
)

// SetOffFirework implements mob.FireworkHooks: a villager's rocket for a won raid, as BDS makes
// it, of the shortest flight and with one star that bursts.
func (m *Mob) SetOffFirework(_ *mob.Mob, at behavior.Vec3, c mob.FireworkColours) {
	r := m.entity.Region()
	if r == nil || m.gone {
		return
	}
	star := item.NewStar(item.StarBurst, []byte{c.Colour}, []byte{c.Fade}, false, false)
	m.s.LaunchFirework(r, mglVec(at), mgl32.Vec3{0, fireworkUseRise, 0}, item.NewRocket(1, star), nil)
}
