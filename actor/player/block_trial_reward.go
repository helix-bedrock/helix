package player

import (
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/block/spawner"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// ejectReward throws out one roll of the picked table for the last registered player, who
// then leaves the run.
func (t *TrialSpawner) ejectReward(r *world.Region, pos cube.Pos, block uint32, ominous bool) {
	s := t.s
	at := blockVec(pos).Add(mgl32.Vec3{0.5, spawner.EjectHeight, 0.5})
	if t.rules.Reward() != "" && s.entityLoot != nil {
		c := s.lootContext(lootRandom{})
		for _, d := range s.entityLoot.Roll(t.rules.Reward(), c, nil) {
			for _, it := range s.lootStacks(d) {
				s.spawnItemFor(r, it, at, spawner.EjectVelocity(), 0, 0)
			}
		}
	}
	playSound(r, pos, s.blockSound(packet.SoundEventTrialSpawnerEjectItem, at, block), nil)
	levelEvent(r, pos, blockVec(pos), packet.LevelEventParticlesTrialSpawnerEjecting, int32(nbtnum.Bool(ominous)))
	t.rules.Paid()
	r.SaveBlockEntity(pos)
}

// dropOminousItem is an ominous run's item drop, as BDS 1.26.70: when a registered player
// counts, one random coin picks the run's own mobs (if it has any) or the registered players
// as candidates, one candidate that counts is picked at random, and an item spawner goes 2 to
// 5 blocks over its head, holding an item picked by weight from the ominous drop table.
func (t *TrialSpawner) dropOminousItem(r *world.Region, pos cube.Pos, cfg *spawner.Config) {
	s := t.s
	if cfg.OminousDrops == "" || s.entityLoot == nil || len(t.rules.Players()) == 0 {
		return
	}
	corner := blockVec(pos)
	sc := s.scratch()
	defer sc.done()
	sc.list = r.AppendEntitiesIn(sc.list, corner[0]-spawner.TrackRange, corner[2]-spawner.TrackRange, corner[0]+spawner.TrackRange, corner[2]+spawner.TrackRange)
	anyPlayer := false
	for _, id := range t.rules.Players() {
		if _, ok := t.dropTarget(sc.list, id, pos); ok {
			anyPlayer = true
			break
		}
	}
	if !anyPlayer {
		return
	}
	ids := t.rules.Players()
	if rand.IntN(2) == 0 && len(t.rules.Mobs()) > 0 { //nolint:gosec // gameplay randomness
		ids = t.rules.Mobs()
	}
	var head mgl32.Vec3
	n := 0
	for _, id := range ids {
		if at, ok := t.dropTarget(sc.list, id, pos); ok {
			if n++; rand.IntN(n) == 0 { //nolint:gosec // gameplay randomness
				head = at
			}
		}
	}
	if n == 0 {
		return
	}
	at, ok := s.ominousSpot(r, head)
	if !ok {
		return
	}
	item, ok := s.ominousDrop(cfg.OminousDrops)
	if !ok {
		return
	}
	s.spawnOminousItemSpawner(r, at, item)
	levelEvent(r, pos, corner, packet.LevelEventParticlesTrialSpawnerSpawning, 1)
}

// dropTarget is the head of the entity id among list when it can have an item dropped over
// it: alive, not creative or spectating, its feet within the spawner's range.
func (t *TrialSpawner) dropTarget(list []*world.Entity, id int64, pos cube.Pos) (mgl32.Vec3, bool) {
	for _, e := range list {
		if e.UniqueID() != id {
			continue
		}
		switch o := e.Owner().(type) {
		case *Player:
			if o.entity == nil || o.dead() || o.creative() || o.spectating() {
				return mgl32.Vec3{}, false
			}
			feet := o.feet()
			return feet.Add(mgl32.Vec3{0, o.headHeight(), 0}), t.rules.ItemInRange(feet, pos)
		case *Mob:
			if o.gone || o.m.Dead() {
				return mgl32.Vec3{}, false
			}
			return mglVec(o.m.Head()), t.rules.ItemInRange(e.Position(), pos)
		}
		return mgl32.Vec3{}, false
	}
	return mgl32.Vec3{}, false
}

// ominousDrop rolls the table and picks one of the rolled stacks by weight; every entry of
// the vanilla table has weight 1, so each rolled stack is as likely.
func (s *Host) ominousDrop(table string) (ItemStack, bool) {
	c := s.lootContext(lootRandom{})
	var item ItemStack
	n := 0
	for _, d := range s.entityLoot.Roll(table, c, nil) {
		for _, it := range s.lootStacks(d) {
			if n++; rand.IntN(n) == 0 { //nolint:gosec // gameplay randomness
				item = it
			}
		}
	}
	return item, !item.Empty()
}

// ominousSpot is where an ominous item spawner goes over head, as BDS 1.26.70: 2 to 5
// blocks straight up when nothing is in the way, else the middle of the block under the
// first block hit; false when that is head's own block or has a collision box.
func (s *Host) ominousSpot(r *world.Region, head mgl32.Vec3) (mgl32.Vec3, bool) {
	up := head.Add(mgl32.Vec3{0, float32(rand.IntN(4) + 2), 0}) //nolint:gosec // gameplay randomness
	_, hit, _, _, ok := s.clipBlocks(r, head, up)
	if !ok {
		return up, true
	}
	below := hit.Side(cube.FaceDown)
	if below == world.BlockAt(head) {
		return mgl32.Vec3{}, false
	}
	if b, ok := r.Block(below, 0); !ok || len(s.shapes().At(r, below, b)) > 0 {
		return mgl32.Vec3{}, false
	}
	return blockCenter(below), true
}
