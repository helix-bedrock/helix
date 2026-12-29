package player

import (
	"math/rand/v2"
	"slices"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
)

// What /playback (debug/playback) needs of players: their input in its hands, and their clients told of a world that
// was put back.

// Dimensions are the open dimensions the players are in. Runs: anywhere.
func (h *Host) Dimensions() []*world.Dimension {
	return slices.DeleteFunc([]*world.Dimension{h.overworld, h.nether, h.end}, func(d *world.Dimension) bool { return d == nil })
}

// Rand is the generator for what is rolled where no region is at hand: its state is a part of the world, so a world put
// back to an earlier tick rolls the same again. On a region use the region's (world.Region.Rand). Runs: anywhere.
func (h *Host) Rand() *rand.Rand {
	if h.overworld != nil {
		return h.overworld.Rand()
	}
	return rand.New(noWorld{}) //nolint:gosec // gameplay randomness
}

// noWorld is what a Host without a world rolls with.
type noWorld struct{}

// Uint64 is the next number.
func (noWorld) Uint64() uint64 { return rand.Uint64() } //nolint:gosec // gameplay randomness

// rolls is a generator of the world as the rules of loot, effects, breathing and traders roll with it.
type rolls struct{ *rand.Rand }

// Intn is a number in [0, n), 0 when n is 0 or less.
func (r rolls) Intn(n int32) int32 {
	if n <= 0 {
		return 0
	}
	return r.Rand.Int32N(n)
}

// Int32N is Intn.
func (r rolls) Int32N(n int32) int32 { return r.Intn(n) }

// NextInt is Intn.
func (r rolls) NextInt(n int32) int32 { return r.Intn(n) }

// Float is a number in [0, 1).
func (r rolls) Float() float32 { return r.Float32() }

// NextFloat is Float.
func (r rolls) NextFloat() float32 { return r.Float32() }

// NextBool is true half the time.
func (r rolls) NextBool() bool { return r.IntN(2) == 0 }

// NextGaussian is a number of the normal distribution around 0.
func (r rolls) NextGaussian() float32 { return float32(r.NormFloat64()) }

// InputTap is given a packet a player sent before the world gets it, and reports whether it keeps it: then only Feed
// brings it to the world. While there is one, handled packets are not read into again, so it may keep them. Runs: the player's network goroutine.
type InputTap func(p *Player, pk packet.Packet) bool

// TapInput has tap see every packet for the world from now on, nil for nobody. Runs: anywhere.
func (h *Host) TapInput(tap InputTap) {
	if tap == nil {
		h.inputTap.Store(nil)
		return
	}
	h.inputTap.Store(&tap)
}

// Feed gives the world a packet as if the player sent it now; false if too many wait. Runs: anywhere.
func (p *Player) Feed(pk packet.Packet) bool { return p.input.push(pk) }

// Unhandled takes out what the player sent and the world did not handle yet. Runs: while the player's region is held.
func (p *Player) Unhandled() []packet.Packet { return slices.Clone(p.input.take()) }

// Resync tells the client all it knows of its own player again, after the world was put back: where it is, its items,
// attributes, effects and abilities, and the time and weather. control is whether the player acts again: only then the
// world waits for the client to take its new place. Runs: the player's region, or while it is held.
func (p *Player) Resync(control bool) {
	if p.entity == nil {
		return
	}
	at := p.entity.Position()
	rot := p.entity.Rotation()
	waits := p.teleportWait.pending.Load()
	p.send(&packet.MovePlayer{
		EntityRuntimeID: p.runtimeID, Position: at, Pitch: rot.Pitch, Yaw: rot.Yaw, HeadYaw: rot.HeadYaw,
		Mode: packet.MoveModeTeleport, Tick: p.entity.Tick(), TeleportData: teleportCause(packet.TeleportCauseUnknown),
	})
	if !control {
		p.teleportWait.pending.Store(waits)
	}
	p.sendWorldState()
	p.send(&packet.SetPlayerGameType{GameType: p.gameMode}, &packet.UpdateAbilities{AbilityData: p.abilities.Data(p.uniqueID)},
		&packet.UpdateAttributes{EntityRuntimeID: p.runtimeID, Attributes: p.attributes.list()}, actorData(p.runtimeID, p.ownMetadata()))
	p.sendOwnItems()
	p.sendEffects()
	p.flush()
}

// Rewinding notes what the store may have of the world's lists, before the world is put back. Call done after that: all
// that is saved apart from the chunks is then saved again, as the store has it as it was later.
func (h *Host) Rewinding() (done func()) {
	areas, functions := h.ticking.areas.Rewinding(), h.functions.schedule.Rewinding()
	return func() {
		areas()
		functions()
		h.board.Unsaved()
		h.mobEvents.Unsaved()
		if h.maps != nil {
			h.maps.Unsaved()
		}
		for _, d := range h.pois {
			d.index.Unsaved()
		}
		for _, t := range h.traders {
			t.mu.Lock()
			t.unsaved = true
			t.mu.Unlock()
		}
	}
}

// Apart runs fn, which reads the Host or the world's settings from a goroutine of its own, such as the one saving
// level.dat, while nothing copies or puts back their memory (debug/playback), so it never sees a world that is half of
// one tick and half of another. fn must not wait for a region or the global owner, nor call Apart. Runs: anywhere but in Still.
func (h *Host) Apart(fn func()) {
	h.apart.RLock()
	defer h.apart.RUnlock()
	fn()
}

// Still runs fn while no work of Apart runs. Hold the dimensions and the clock first (HoldClock).
func (h *Host) Still(fn func()) {
	h.apart.Lock()
	defer h.apart.Unlock()
	fn()
}
