// Package endfight is the End's dragon fight as BDS runs it: the exit portal, the dragon and
// its respawn with four end crystals, the egg, and the ring of end gateways that opens one per
// kill, all kept in the End's level key.
//
// API: internal; plugins reach it through helix.Server.
package endfight

import (
	"errors"
	"log/slog"
	"math"
	rnd "math/rand/v2"
	"sync"
	"sync/atomic"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/game/gamerule"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/nbt"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/dbkey"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/worldgen/end"
	"github.com/helix-bedrock/worldgen/rand"
)

// The End's level key fields Helix reads and writes for the dragon fight. BDS keeps
// {data: {DragonFight: {...}}}; Helix only keeps where the exit portal stands, and has
// not compared the rest of BDS's fields yet.
const (
	endKeyData        = "data"
	endKeyDragonFight = "DragonFight"
	endKeyExitPortal  = "ExitPortalLocation"
	// endKeyGateways is the ring gateways not opened yet, as indices 0 to 19 in the order
	// they open from the end of the list.
	endKeyGateways = "Gateways"
	// endKeyDragonKilled is set once the fight's dragon died; endKeyPreviouslyKilled stays
	// set from the first kill on; endKeyDragonSpawned is set while a dragon was spawned
	// and not killed yet. All are bytes, 0 or 1.
	endKeyDragonKilled     = "DragonKilled"
	endKeyPreviouslyKilled = "PreviouslyKilled"
	endKeyDragonSpawned    = "DragonSpawned"
	// endKeyDragonUUID is the unique ID of the fight's dragon, an int64.
	endKeyDragonUUID = "DragonUUID"
	// endKeyVersion is the version of the fight's record, a byte: none until it is read back once.
	endKeyVersion = "DragonFightVersion"
)

// The dragon fight's numbers, as BDS.
const (
	// dragonSpawnY is the height the dragon spawns at, above the origin.
	dragonSpawnY = 128
	// dragonFirstXP is the experience the first dragon drops; dragonLaterXP every later one.
	dragonFirstXP = 12000
	dragonLaterXP = 500
)

// The ring of end gateways a dragon's death opens one by one, as BDS: 20 places on a
// circle of radius 96 around the exit portal at height 75, in an order shuffled from
// the level seed.
const (
	// GatewayCount is how many gateways the ring has.
	GatewayCount = 20
	// endGatewayRadius is the ring's radius in blocks; endGatewayY its height.
	endGatewayRadius = 96
	endGatewayY      = 75
)

// Config is what a Fight works on. Every field but Log is required.
type Config struct {
	// Log takes what goes wrong; nil means slog's default.
	Log *slog.Logger
	// Registry has the block types the portal, pillars and egg are built from.
	Registry *registry.Registry
	// Store keeps the fight in the End's level key.
	Store mcdb.WorldStore
	// Seed is the world's seed, which the order the ring's gateways open in comes from.
	Seed int64
	// MobEvents says whether the dragon may come now.
	MobEvents *gamerule.MobEvents
	// Dimension is the End, Generator what makes its chunks: vanilla's gives the exit portal
	// and the pillars, with any other the fight builds none.
	Dimension *world.Dimension
	Generator world.Generator
	// Host returns what runs the players, nil before the server started them.
	Host func() *player.Host
}

// Fight is the End's dragon fight: its saved state, the exit portal, the ring of gateways and
// the dragon's respawn. Safe from any goroutine, except where a method says otherwise.
type Fight struct {
	log       *slog.Logger
	reg       *registry.Registry
	store     mcdb.WorldStore
	seed      int64
	mobEvents *gamerule.MobEvents
	// dim is the End, gen its generator.
	dim *world.Dimension
	gen world.Generator
	// host returns what runs the players, nil before the server started them.
	host func() *player.Host

	// podium is set once the exit portal was looked at this run.
	podium atomic.Bool
	// mu keeps the End's level key read, changed and written by one at a time.
	mu sync.Mutex
	// area keeps the chunks the fight's dragon flies over loaded while it lives
	// (dragonAreaRadius); nil while there is no live dragon. Guarded by mu.
	area *world.Ticket
	// waits is set while the fight's first dragon waits for its mob event to be on.
	waits atomic.Bool
	// respawnMu guards respawn; taken before mu when both are held.
	respawnMu sync.Mutex
	// respawn is the dragon's respawn in progress, if any.
	respawn dragonRespawn
	// watched are the pillar crystals the last respawn built, which the dragon hears of when they are
	// broken. As in BDS they are forgotten at a restart, and a new End's crystals are never among them.
	// Guarded by respawnMu.
	watched map[int64]struct{}
	// portalTick counts Tick's calls for the exit portal check; only Tick touches it.
	portalTick int32
}

// New returns the fight of an open End. It does nothing until the first player enters
// ([Fight.Enter]).
func New(c Config) *Fight {
	if c.Log == nil {
		c.Log = slog.Default()
	}
	return &Fight{
		log: c.Log, reg: c.Registry, store: c.Store, seed: c.Seed, mobEvents: c.MobEvents,
		dim: c.Dimension, gen: c.Generator, host: c.Host,
	}
}

// ErrNoEnd is returned for the End's gateway ring while the End is closed or the
// server is not running.
var ErrNoEnd = errors.New("helix: the End is not open")

// exitPortalSource is the End generator's exit portal shape.
type exitPortalSource interface {
	ExitPortal(open bool) []end.PodiumBlock
}

// endLandSource is the End generator's land query.
type endLandSource interface {
	ChunkHasLand(chunkX, chunkZ int32) bool
}

// Land is the End generator's land query, nil when the End has no such generator
// (a void world).
func (f *Fight) Land() func(chunkX, chunkZ int32) bool {
	if src, ok := f.gen.(endLandSource); ok {
		return src.ChunkHasLand
	}
	return nil
}

// Enter builds the End's exit portal, closed, the first time a player arrives in the
// End, as BDS's EndDragonFight spawns it when the fight starts rather than
// in generation. With no dragon yet it stays closed. Runs: a player's region.
func (f *Fight) Enter() {
	if f.dim == nil || !f.podium.CompareAndSwap(false, true) {
		return
	}
	// A dragon saved alive by an earlier run gets its area back with the first arrival.
	defer f.holdDragonArea()
	src, ok := f.gen.(exitPortalSource)
	if !ok {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	fight, data := f.load()
	f.upgrade(fight, data)
	defer f.spawnDragon(fight, data)
	if fightFlag(fight, endKeyRespawning) {
		// A respawn the server stopped during starts again if its crystals are still there.
		defer f.CrystalPlaced()
	}
	if _, built := fight[endKeyExitPortal]; built {
		return
	}
	blocks := src.ExitPortal(false)
	if len(blocks) == 0 {
		return
	}
	low := blocks[0].Y
	for _, b := range blocks {
		low = min(low, b.Y)
	}
	f.setExitPortal(blocks)
	fight[endKeyExitPortal] = []int32{0, low + 1, 0}
	f.save(fight, data)
}

// fightVersion is the version of a fight's record that was read back.
const fightVersion = 1

// upgrade brings a fight's record without a version, one of an End that opened in the run before, to
// fightVersion. As on BDS 1.26.70 that forgets that a dragon was killed: the next one gives the egg and
// the first dragon's experience again. The caller holds mu.
func (f *Fight) upgrade(fight, data map[string]any) {
	_, begun := fight[endKeyDragonSpawned]
	if v, _ := fight[endKeyVersion].(byte); !begun || v >= fightVersion {
		return
	}
	fight[endKeyVersion], fight[endKeyPreviouslyKilled] = byte(fightVersion), byte(0)
	f.save(fight, data)
}

// spawnDragon spawns the fight's first ender dragon above the exit portal, as BDS's fight
// does when the End is first entered: at (0, 128, 0) facing a random way, once, and never
// after the dragon was killed. While the dragon's mob event is off it waits for the event
// (checkDragonWaits). The caller holds mu.
func (f *Fight) spawnDragon(fight, data map[string]any) {
	host := f.host()
	if host == nil || fightFlag(fight, endKeyDragonKilled) || fightFlag(fight, endKeyDragonSpawned) {
		return
	}
	if !f.mobEvents.Allowed(gamerule.EnderDragon) {
		f.waits.Store(true)
		return
	}
	yaw := rnd.Float32() * 360 //nolint:gosec // a look direction, not a secret
	f.dim.RunAt(world.ChunkPos(0, 0), func(*world.Region) {
		m, ok := host.SpawnMob(f.dim, entityname.EnderDragon, mgl32.Vec3{0, dragonSpawnY, 0}, yaw)
		if !ok {
			return
		}
		f.mu.Lock()
		fight, data := f.load()
		fight[endKeyDragonUUID] = m.Entity().UniqueID()
		f.save(fight, data)
		f.mu.Unlock()
	})
	delete(fight, endKeyDragonUUID)
	fight[endKeyDragonSpawned] = byte(1)
	f.save(fight, data)
}

// checkDragonWaits spawns the dragon that waited for its mob event, once the event is on again
// and a player is near the End's origin, as BDS's fight does. Runs: the server's global loop.
func (f *Fight) checkDragonWaits() {
	if !f.waits.Load() || !f.mobEvents.Allowed(gamerule.EnderDragon) || !f.playerNearEndOrigin() {
		return
	}
	f.waits.Store(false)
	f.mu.Lock()
	fight, data := f.load()
	f.spawnDragon(fight, data)
	f.mu.Unlock()
	f.holdDragonArea()
}

// dragonAreaRadius is how far, in blocks, around the End's origin the chunks stay loaded
// while the fight's dragon lives: its outer ring of path nodes, 60 out, and its body around
// it. BDS keeps those chunks loaded through the players' view distance, which reaches them
// from the platform; Helix loads only the simulation zone around a player, so the fight
// holds them itself. They are loaded, not ticked: the dragon ticks wherever it is.
const dragonAreaRadius = 96

// holdDragonArea keeps the chunks around the End's origin loaded while the fight has a
// dragon that was spawned and not killed, so it keeps flying while the players stand
// further out than they simulate.
func (f *Fight) holdDragonArea() {
	f.mu.Lock()
	defer f.mu.Unlock()
	fight, _ := f.load()
	alive := fightFlag(fight, endKeyDragonSpawned) && !fightFlag(fight, endKeyDragonKilled)
	switch {
	case alive && f.area == nil && f.dim != nil:
		f.area = f.dim.KeepLoaded(world.Radius(0, 0, dragonAreaRadius), false)
	case !alive && f.area != nil:
		f.area.Release()
		f.area = nil
	}
}

// DragonDied ends the fight when the dragon's death has run its course, as BDS's fight
// does: the exit portal opens, the next ring gateway opens, the dragon egg is placed on
// the portal's pillar on the first kill only, and the dragon drops dragonFirstXP
// experience the first time and dragonLaterXP after. The death of a dragon that is not the fight's
// changes nothing. Runs: the region of the dragon id.
func (f *Fight) DragonDied(id int64) int32 {
	f.mu.Lock()
	fight, data := f.load()
	if !isDragon(fight, id) {
		f.mu.Unlock()
		return dragonFirstXP
	}
	first := !fightFlag(fight, endKeyPreviouslyKilled)
	fight[endKeyDragonKilled], fight[endKeyPreviouslyKilled] = byte(1), byte(1)
	fight[endKeyDragonSpawned] = byte(0)
	f.save(fight, data)
	f.mu.Unlock()
	f.holdDragonArea()

	if src, ok := f.gen.(exitPortalSource); ok && f.dim != nil {
		f.placeExitPortal(src.ExitPortal(true), first)
	}
	if _, err := f.SpawnGateway(nil); err != nil {
		f.log.Warn("open the End's next gateway", "err", err)
	}
	return dragonReward(!first)
}

// dragonReward is a dragon's whole experience, by whether one was killed before.
func dragonReward(killedBefore bool) int32 {
	if killedBefore {
		return dragonLaterXP
	}
	return dragonFirstXP
}

// isDragon reports whether the dragon id is the one fight is about: the one it spawned, or any while it
// knows none.
func isDragon(fight map[string]any, id int64) bool {
	own, known := fight[endKeyDragonUUID].(int64)
	return !fightFlag(fight, endKeyDragonKilled) && (!known || own == id)
}

// DragonXP is the experience the dragon id drops in all: dragonLaterXP for the fight's own once a
// dragon was killed, dragonFirstXP for every other. Runs: the dragon's region.
func (f *Fight) DragonXP(id int64) int32 {
	f.mu.Lock()
	fight, _ := f.load()
	before := isDragon(fight, id) && fightFlag(fight, endKeyPreviouslyKilled)
	f.mu.Unlock()
	return dragonReward(before)
}

// placeExitPortal sets the exit portal's blocks and, with egg, puts the dragon egg on
// top of its pillar.
func (f *Fight) placeExitPortal(blocks []end.PodiumBlock, egg bool) {
	f.setExitPortal(blocks)
	if !egg {
		return
	}
	f.dim.RunAt(world.ChunkPos(0, 0), func(r *world.Region) {
		id, ok := f.reg.Blocks.Block(blockname.DragonEgg)
		if !ok {
			return
		}
		air := f.reg.Blocks.Air()
		top := f.dim.Range()[1]
		for y := top; y > f.dim.Range()[0]; y-- {
			if b, _ := r.Block(cube.Pos{0, y, 0}, 0); b != air {
				pos := cube.Pos{0, y + 1, 0}
				if r.SetBlock(pos, 0, id) {
					r.UpdateNeighbours(pos)
				}
				return
			}
		}
	})
}

// fightFlag reads a byte flag of the fight compound.
func fightFlag(fight map[string]any, key string) bool {
	v, _ := fight[key].(byte)
	return v != 0
}

// save writes the End's level key back. As in BDS an empty gateway list is
// filled again first.
func (f *Fight) save(fight, data map[string]any) {
	if len(nbtnum.Ints(fight[endKeyGateways])) == 0 {
		fight[endKeyGateways] = GatewayOrder(f.seed)
	}
	data[endKeyDragonFight] = fight
	value, err := nbt.MarshalEncoding(map[string]any{endKeyData: data}, nbt.LittleEndian)
	if err == nil {
		err = f.store.StoreLevel(dbkey.TheEnd, value)
	}
	if err != nil {
		f.log.Error("save the End's dragon fight", "err", err)
	}
}

// GatewayOrder is the ring's 20 places shuffled as BDS shuffles them: a Mersenne
// Twister seeded with the low 32 bits of the level seed, and for each place from the
// second on a swap with one drawn from it and those before it. They open from the end of
// the list.
func GatewayOrder(seed int64) []int32 {
	mt := rand.NewMT(uint32(seed)) //nolint:gosec // BDS takes the low 32 bits
	l := make([]int32, GatewayCount)
	for i := range l {
		l[i] = int32(i) //nolint:gosec // under 20
	}
	for i := 1; i < len(l); i++ {
		if j := int(mt.Uint32() % uint32(i+1)); j != i { //nolint:gosec // under 20
			l[i], l[j] = l[j], l[i]
		}
	}
	return l
}

// GatewayPlace is where ring gateway i stands: angle 2*(i*0.15707964 - 3.1415927)
// in 32-bit floats as BDS works it out, x and z cut toward 0.
func GatewayPlace(i int32) cube.Pos {
	a := float32(2) * (float32(i)*0.15707964 - 3.1415927)
	x := float32(math.Cos(float64(a))) * endGatewayRadius
	z := float32(math.Sin(float64(a))) * endGatewayRadius
	return cube.Pos{int(x), endGatewayY, int(z)}
}

// SpawnGateway opens the next gateway of the ring around the End's exit portal, as a
// dragon's death does: the next place from the saved list (filled and shuffled again
// once all 20 are open) gets a gateway in its frame, linked with an outer gateway built
// as a gateway with no exit builds one. It returns the ring gateway's position at once;
// the building happens over the next ticks, off the region ticks for loading, and done,
// if not nil, then gets the outer gateway's position or false if its chunks never
// loaded. ErrNoEnd if the End is closed or the server is not running. Runs: anywhere.
func (f *Fight) SpawnGateway(done func(outer cube.Pos, ok bool)) (cube.Pos, error) {
	host := f.host()
	if f.dim == nil || host == nil {
		return cube.Pos{}, ErrNoEnd
	}
	f.mu.Lock()
	fight, data := f.load()
	list := nbtnum.Ints(fight[endKeyGateways])
	if len(list) == 0 {
		list = GatewayOrder(f.seed)
	}
	ring := GatewayPlace(list[len(list)-1])
	fight[endKeyGateways] = list[:len(list)-1]
	f.save(fight, data)
	f.mu.Unlock()
	host.LinkEndGateway(ring, true, done)
	return ring, nil
}

// load reads the End's level key: its DragonFight compound and the data
// compound around it, empty when there is none.
func (f *Fight) load() (fight, data map[string]any) {
	fight, data = map[string]any{}, map[string]any{}
	value, err := f.store.LoadLevel(dbkey.TheEnd)
	if err != nil {
		if !errors.Is(err, mcdb.ErrNotFound) {
			f.log.Warn("read the End's level key", "err", err)
		}
		return fight, data
	}
	var m map[string]any
	if err := nbt.UnmarshalEncoding(value, &m, nbt.LittleEndian); err != nil {
		f.log.Warn("read the End's level key", "err", err)
		return fight, data
	}
	if d, ok := m[endKeyData].(map[string]any); ok {
		data = d
	}
	if saved, ok := data[endKeyDragonFight].(map[string]any); ok {
		fight = saved
	}
	return fight, data
}
