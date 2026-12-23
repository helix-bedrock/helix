package farm

import (
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/game/daytime"
	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"

	"github.com/go-gl/mathgl/mgl32"
)

// Eyeblossoms, matching BDS 1.26.70 (read in the code and measured on a server):
//
//   - In the Overworld an eyeblossom is open from 12601 to 23400 ticks of the day and closed the
//     rest of it. In the Nether and the End it stays as it is.
//   - A random tick, with no chance to fail, turns one that is not as the time asks. Its queued tick
//     does the same, once it has checked what it stands on.
//   - One that turns has every eyeblossom of its old kind within 3 blocks on x and z and 2 on y
//     look at the time too, after 5 to 10 ticks per block of distance, so a field turns as a wave.
//   - It sounds, shows its particle and is a block_change for sculk.
//   - One in a flower pot turns on the pot's random tick, without telling its neighbours.
const (
	// eyeblossomOpens and eyeblossomCloses are the first tick of the day it is open and closed at.
	eyeblossomOpens  = 12601
	eyeblossomCloses = 23401
	// eyeblossomReach and eyeblossomReachY are how far one that turns wakes others.
	eyeblossomReach  = 3
	eyeblossomReachY = 2
	// eyeblossomDelay is the least delay per block of distance, and what chance may add to it.
	eyeblossomDelay = 5
	// particleEyeblossomOpens and particleEyeblossomCloses are the particle types a 1.26.70 server
	// names in the event; packet's list of them is 1.26.60's, where they had other numbers.
	particleEyeblossomOpens  = 96
	particleEyeblossomCloses = 97
)

// eyeblossomKit holds the two eyeblossoms.
type eyeblossomKit struct {
	open, closed uint32
}

func (t *Ticker) newEyeblossomKit() *eyeblossomKit {
	b := t.blocks
	k := &eyeblossomKit{open: blockOrNone(b, blockname.OpenEyeblossom), closed: blockOrNone(b, blockname.ClosedEyeblossom)}
	for id := range uint32(len(t.info)) { //nolint:gosec // the registry's block count fits uint32
		if b.Name(id) == blockname.FlowerPot {
			t.info[id].kind = kindPot
		}
	}
	return k
}

// PotFunc is a flower pot's random tick: what the pot holds is with its block entity. Runs: owner
// of the region.
type PotFunc func(r *world.Region, pos cube.Pos)

// SetPots sets what a flower pot's random tick runs; nil for nothing. Runs: any goroutine.
func (t *Ticker) SetPots(f PotFunc) {
	if f == nil {
		t.pots.Store(nil)
		return
	}
	t.pots.Store(&f)
}

// IsOpenEyeblossom reports whether block is an open eyeblossom, which poisons bees. Safe from any
// goroutine.
func (t *Ticker) IsOpenEyeblossom(block uint32) bool { return block == t.eyeblossomKit.open }

// EyeblossomNow is what the eyeblossom block turns into at this time of day in the dimension of r,
// false for one that is as it should be and for any other block. Runs: owner of the region.
func (t *Ticker) EyeblossomNow(r *world.Region, block uint32) (uint32, bool) {
	k, c := t.eyeblossomKit, t.clock.Load()
	if block != k.open && block != k.closed || c == nil || r.Dimension().ID() != mcdb.Overworld {
		return 0, false
	}
	now := k.closed
	if at := c.Time() % daytime.DayLength; at >= eyeblossomOpens && at < eyeblossomCloses {
		now = k.open
	}
	return now, now != block
}

// turnEyeblossom opens or closes the eyeblossom at pos when the time asks for it, and wakes the
// others around it.
func (t *Ticker) turnEyeblossom(r *world.Region, pos cube.Pos, block uint32) {
	next, turns := t.EyeblossomNow(r, block)
	if !turns {
		return
	}
	t.set(r, pos, next)
	rng := t.rng(r)
	for dx := -eyeblossomReach; dx <= eyeblossomReach; dx++ {
		for dy := -eyeblossomReachY; dy <= eyeblossomReachY; dy++ {
			for dz := -eyeblossomReach; dz <= eyeblossomReach; dz++ {
				at := pos.Add(cube.Pos{dx, dy, dz})
				if b, ok := r.Block(at, 0); !ok || b != block {
					continue
				}
				least := eyeblossomDelay * int32(mgl32.Vec3{float32(dx), float32(dy), float32(dz)}.Len())
				r.ScheduleTick(at, block, least+rng.Int32N(least), 0)
			}
		}
	}
	t.ShowEyeblossom(r, pos, next)
}

// ShowEyeblossom tells the players and the sculk near pos that the eyeblossom there, in the ground or
// in a pot, has just become now. Runs: owner of the region.
func (t *Ticker) ShowEyeblossom(r *world.Region, pos cube.Pos, now uint32) {
	at := mgl32.Vec3{float32(pos[0]) + 0.5, float32(pos[1]) + 0.5, float32(pos[2]) + 0.5}
	r.PostGameEvent(world.GameEvent{ID: int32(gameevent.BlockChange), Pos: at})
	sound, particle := packet.SoundEventClose, int32(particleEyeblossomCloses)
	if t.IsOpenEyeblossom(now) {
		sound, particle = packet.SoundEventOpen, particleEyeblossomOpens
	}
	r.Broadcast(pos, &packet.LevelSoundEvent{SoundType: sound, Position: at, ExtraData: int32(t.blocks.Hash(now))}, nil) //nolint:gosec // hashes are sent as int32
	r.Broadcast(pos, &packet.LevelEvent{EventType: packet.LevelEventParticleGenericSpawn, Position: at, EventData: particle}, nil)
}
