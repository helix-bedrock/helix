package player

import (
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// Bartering (piglins), matching BDS 1.26.60's barter goal: the loot of the barter table is
// thrown at the item's speed the goal picked, and the player who handed the item over gets
// the PiglinBarter event, as BDS's barter goal sends it.

// barterThrowTime is the throw time of a barter item; it has no pick-up delay.
const barterThrowTime = 5

// SpawnBarterLoot implements mob.BarterHooks. Like every mob loot roll, nothing drops
// without doMobLoot.
func (m *Mob) SpawnBarterLoot(_ *mob.Mob, table string, at, vel behavior.Vec3) {
	r := m.region()
	if r == nil || m.gone || m.s.entityLoot == nil || !m.s.mobLoot() {
		return
	}
	c := m.lootContext(r)
	pos, v := mglVec(at), mglVec(vel)
	for _, d := range m.s.entityLoot.Roll(table, c, nil) {
		for _, it := range m.s.lootStacks(d) {
			m.s.spawnItemFor(r, m.s.freshStack(it), pos, v, 0, barterThrowTime)
		}
	}
}

// BarterDone implements mob.BarterHooks: the giver, when it is a player in the region, gets
// the PiglinBarter event with the item's ID.
func (m *Mob) BarterDone(_ *mob.Mob, giver behavior.ID, item string, targeting bool) {
	r := m.region()
	if r == nil {
		return
	}
	p := m.s.ownerPlayer(r, giver)
	if p == nil {
		return
	}
	var id int32
	if t, ok := m.s.reg.Items.ByName(item); ok {
		id = int32(t.ID)
	}
	p.send(&packet.Event{
		EntityRuntimeID: p.entity.UniqueID(),
		UsePlayerID:     true,
		Event:           &protocol.PiglinBarterEvent{ItemID: id, WasTargetingBarteringPlayer: targeting},
	})
	p.flush()
}

// handOver runs minecraft:interact's admire and barter hand-overs of the held item, before
// the interaction uses it up.
func (p *Player) handOver(o *Mob, it interaction) {
	if !it.Admire && !it.Barter {
		return
	}
	inv := &p.inventory
	held := inv.main[inv.held]
	if held.Empty() {
		return
	}
	giver := behavior.ID(p.entity.UniqueID())
	if it.Admire {
		o.m.StartAdmiring(mobItem(held), giver)
	}
	if it.Barter {
		o.m.StartBarter(giver, held.Name)
	}
}

var _ mob.BarterHooks = (*Mob)(nil)

// portalPiglinOdds is the size of the roll a nether portal block's random tick makes: a
// zombified piglin spawns when the roll is below the difficulty (1 easy, 2 normal, 3
// hard), as BDS rolls it. Each portal block rolls on its own, so a bigger portal spawns
// more often.
const portalPiglinOdds = 2000

// portalPiglinUp is how far above the block it stands on BDS puts a zombified piglin a
// portal spawns.
const portalPiglinUp = 1.1

// TickPortal is a nether portal block's random tick, as BDS's: in the overworld, with the
// world's doMobSpawning rule on and not on peaceful, a roll against the difficulty spawns a
// zombified piglin on the first block below the portal block that holds something on top,
// beside the portal plane. Region tick.
func (s *Host) TickPortal(r *world.Region, pos cube.Pos, block uint32) {
	if r.Dimension() != s.overworld || !s.rules().DoMobSpawning {
		return
	}
	diff := s.Difficulty()
	if diff <= 0 || rand.Int32N(portalPiglinOdds) >= diff { //nolint:gosec // gameplay randomness
		return
	}
	at := pos
	for at[1] > 0 {
		b, ok := r.Block(at, 0)
		if !ok {
			return
		}
		if s.topSupport(b) {
			break
		}
		at[1]--
	}
	if at[1] <= 0 {
		return
	}
	if above, ok := r.Block(at.Side(cube.FaceUp), 0); !ok || s.reg.Blocks.Properties(above).SolidMaterial {
		return
	}
	// The piglin stands one and a half blocks out from the portal's corner, across the
	// portal's plane.
	spot := mgl32.Vec3{float32(at[0]) + 0.5, float32(at[1]) + portalPiglinUp, float32(at[2]) + 0.5}
	if axis, _ := s.reg.Blocks.States(block)[statename.PortalAxis].(string); axis == "z" {
		spot[0]++
	} else {
		spot[2]++
	}
	s.SpawnMob(r.Dimension(), entityname.ZombiePigman, spot, rand.Float32()*360) //nolint:gosec // a look direction
}

const (
	// eventImportantBlockDestroyed makes a piglin go for a player near it.
	eventImportantBlockDestroyed = "important_block_destroyed_event"
	// importantBlockReach is how far from the destroyed vehicle, on each axis, piglins notice.
	importantBlockReach = 16
)

// importantBlockDestroyed matches BDS when a chest minecart or a boat with a chest is destroyed
// at pos: the grown piglins around run their important-block event, whoever destroyed it. BDS
// does it for no block, and not for brutes. Runs: owner of r.
func (s *Host) importantBlockDestroyed(r *world.Region, pos mgl32.Vec3) {
	const n = importantBlockReach
	sc := s.scratch()
	defer sc.done()
	// Look a little wider than the box: entity positions are their feet, not their box.
	sc.list = r.AppendActorsTouching(sc.list, pos.Sub(mgl32.Vec3{n, n, n}), pos.Add(mgl32.Vec3{n, n, n}), 2)
	for _, e := range sc.list {
		o, ok := e.Owner().(*Mob)
		if !ok || o.gone || o.m.Type() != entityname.Piglin || o.m.Flag(behavior.FlagBaby) {
			continue
		}
		o.m.RunEvent(eventImportantBlockDestroyed)
	}
}
