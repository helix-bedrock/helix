package helix

import (
	"errors"
	"math"
	rnd "math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"

	"github.com/helix-bedrock/helix/game/mobevent"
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
	// endGatewayCount is how many gateways the ring has.
	endGatewayCount = 20
	// endGatewayRadius is the ring's radius in blocks; endGatewayY its height.
	endGatewayRadius = 96
	endGatewayY      = 75
)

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

// endLand is the End generator's land query, nil when the End has no such generator
// (a void world).
func (s *Server) endLand() func(chunkX, chunkZ int32) bool {
	if src, ok := s.endGen.(endLandSource); ok {
		return src.ChunkHasLand
	}
	return nil
}

// enterEnd builds the End's exit portal, closed, the first time a player arrives in the
// End, as BDS's EndDragonFight spawns it when the fight starts rather than
// in generation. With no dragon yet it stays closed. Runs: a player's region.
func (s *Server) enterEnd() {
	if s.end == nil || !s.endPodium.CompareAndSwap(false, true) {
		return
	}
	// A dragon saved alive by an earlier run gets its area back with the first arrival.
	defer s.holdDragonArea()
	src, ok := s.endGen.(exitPortalSource)
	if !ok {
		return
	}
	s.dragonFightMu.Lock()
	defer s.dragonFightMu.Unlock()
	fight, data := s.dragonFight()
	defer s.spawnDragon(fight, data)
	if fightFlag(fight, endKeyRespawning) {
		// A respawn the server stopped during starts again if its crystals are still there.
		defer s.endCrystalPlaced()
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
	s.setExitPortal(blocks)
	fight[endKeyExitPortal] = []int32{0, low + 1, 0}
	s.saveDragonFight(fight, data)
}

// spawnDragon spawns the fight's first ender dragon above the exit portal, as BDS's fight
// does when the End is first entered: at (0, 128, 0) facing a random way, once, and never
// after the dragon was killed. While the dragon's mob event is off it waits for the event
// (checkDragonWaits). The caller holds dragonFightMu.
func (s *Server) spawnDragon(fight, data map[string]any) {
	host := s.Host()
	if host == nil || fightFlag(fight, endKeyDragonKilled) || fightFlag(fight, endKeyDragonSpawned) {
		return
	}
	if !s.mobEvents.Allowed(mobevent.EnderDragon) {
		s.dragonWaits.Store(true)
		return
	}
	yaw := rnd.Float32() * 360 //nolint:gosec // a look direction, not a secret
	s.end.RunAt(world.ChunkPos(0, 0), func(*world.Region) {
		host.SpawnMob(s.end, entityname.EnderDragon, mgl32.Vec3{0, dragonSpawnY, 0}, yaw)
	})
	fight[endKeyDragonSpawned] = byte(1)
	s.saveDragonFight(fight, data)
}

// checkDragonWaits spawns the dragon that waited for its mob event, once the event is on again
// and a player is near the End's origin, as BDS's fight does. Runs: the server's global loop.
func (s *Server) checkDragonWaits() {
	if !s.dragonWaits.Load() || !s.mobEvents.Allowed(mobevent.EnderDragon) || !s.playerNearEndOrigin() {
		return
	}
	s.dragonWaits.Store(false)
	s.dragonFightMu.Lock()
	fight, data := s.dragonFight()
	s.spawnDragon(fight, data)
	s.dragonFightMu.Unlock()
	s.holdDragonArea()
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
func (s *Server) holdDragonArea() {
	s.dragonFightMu.Lock()
	defer s.dragonFightMu.Unlock()
	fight, _ := s.dragonFight()
	alive := fightFlag(fight, endKeyDragonSpawned) && !fightFlag(fight, endKeyDragonKilled)
	switch {
	case alive && s.dragonArea == nil && s.end != nil:
		s.dragonArea = s.end.KeepLoaded(world.Radius(0, 0, dragonAreaRadius), false)
	case !alive && s.dragonArea != nil:
		s.dragonArea.Release()
		s.dragonArea = nil
	}
}

// dragonDied ends the fight when the dragon's death has run its course, as BDS's fight
// does: the exit portal opens, the next ring gateway opens, the dragon egg is placed on
// the portal's pillar on the first kill only, and the dragon drops dragonFirstXP
// experience the first time and dragonLaterXP after. Runs: the dragon's region.
func (s *Server) dragonDied() int32 {
	s.dragonFightMu.Lock()
	fight, data := s.dragonFight()
	first := !fightFlag(fight, endKeyPreviouslyKilled)
	fight[endKeyDragonKilled], fight[endKeyPreviouslyKilled] = byte(1), byte(1)
	fight[endKeyDragonSpawned] = byte(0)
	s.saveDragonFight(fight, data)
	s.dragonFightMu.Unlock()
	s.holdDragonArea()

	if src, ok := s.endGen.(exitPortalSource); ok && s.end != nil {
		s.placeExitPortal(src.ExitPortal(true), first)
	}
	if _, err := s.SpawnEndGateway(nil); err != nil {
		s.log.Warn("open the End's next gateway", "err", err)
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

// dragonXP is the experience the fight's dragon drops in all: dragonFirstXP until a dragon
// was killed once, dragonLaterXP after. Runs: the dragon's region.
func (s *Server) dragonXP() int32 {
	s.dragonFightMu.Lock()
	fight, _ := s.dragonFight()
	before := fightFlag(fight, endKeyPreviouslyKilled)
	s.dragonFightMu.Unlock()
	return dragonReward(before)
}

// placeExitPortal sets the exit portal's blocks and, with egg, puts the dragon egg on
// top of its pillar.
func (s *Server) placeExitPortal(blocks []end.PodiumBlock, egg bool) {
	s.setExitPortal(blocks)
	if !egg {
		return
	}
	s.end.RunAt(world.ChunkPos(0, 0), func(r *world.Region) {
		id, ok := s.reg.Blocks.Block(blockname.DragonEgg)
		if !ok {
			return
		}
		air := s.reg.Blocks.Air()
		top := s.end.Range()[1]
		for y := top; y > s.end.Range()[0]; y-- {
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

// saveDragonFight writes the End's level key back. As in BDS an empty gateway list is
// filled again first.
func (s *Server) saveDragonFight(fight, data map[string]any) {
	if len(gatewayList(fight)) == 0 {
		fight[endKeyGateways] = endGatewayOrder(s.level.Seed)
	}
	data[endKeyDragonFight] = fight
	value, err := nbt.MarshalEncoding(map[string]any{endKeyData: data}, nbt.LittleEndian)
	if err == nil {
		err = s.worldStore.StoreLevel(dbkey.TheEnd, value)
	}
	if err != nil {
		s.log.Error("save the End's dragon fight", "err", err)
	}
}

// gatewayList is the saved list of ring gateways not opened yet.
func gatewayList(fight map[string]any) []int32 {
	switch l := fight[endKeyGateways].(type) {
	case []int32:
		return l
	case []any:
		out := make([]int32, 0, len(l))
		for _, v := range l {
			if n, ok := v.(int32); ok {
				out = append(out, n)
			}
		}
		return out
	}
	return nil
}

// endGatewayOrder is the ring's 20 places shuffled as BDS shuffles them: a Mersenne
// Twister seeded with the low 32 bits of the level seed, and for each place from the
// second on a swap with one drawn from it and those before it. They open from the end of
// the list.
func endGatewayOrder(seed int64) []int32 {
	mt := rand.NewMT(uint32(seed)) //nolint:gosec // BDS takes the low 32 bits
	l := make([]int32, endGatewayCount)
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

// endGatewayRing is where ring gateway i stands: angle 2*(i*0.15707964 - 3.1415927)
// in 32-bit floats as BDS works it out, x and z cut toward 0.
func endGatewayRing(i int32) cube.Pos {
	a := float32(2) * (float32(i)*0.15707964 - 3.1415927)
	x := float32(math.Cos(float64(a))) * endGatewayRadius
	z := float32(math.Sin(float64(a))) * endGatewayRadius
	return cube.Pos{int(x), endGatewayY, int(z)}
}

// SpawnEndGateway opens the next gateway of the ring around the End's exit portal, as a
// dragon's death does: the next place from the saved list (filled and shuffled again
// once all 20 are open) gets a gateway in its frame, linked with an outer gateway built
// as a gateway with no exit builds one. It returns the ring gateway's position at once;
// the building happens over the next ticks, off the region ticks for loading, and done,
// if not nil, then gets the outer gateway's position or false if its chunks never
// loaded. ErrNoEnd if the End is closed or the server is not running. Runs: anywhere.
func (s *Server) SpawnEndGateway(done func(outer cube.Pos, ok bool)) (cube.Pos, error) {
	host := s.Host()
	if s.end == nil || host == nil {
		return cube.Pos{}, ErrNoEnd
	}
	s.dragonFightMu.Lock()
	fight, data := s.dragonFight()
	list := gatewayList(fight)
	if len(list) == 0 {
		list = endGatewayOrder(s.level.Seed)
	}
	ring := endGatewayRing(list[len(list)-1])
	fight[endKeyGateways] = list[:len(list)-1]
	s.saveDragonFight(fight, data)
	s.dragonFightMu.Unlock()
	host.LinkEndGateway(ring, true, done)
	return ring, nil
}

// dragonFight reads the End's level key: its DragonFight compound and the data
// compound around it, empty when there is none.
func (s *Server) dragonFight() (fight, data map[string]any) {
	fight, data = map[string]any{}, map[string]any{}
	value, err := s.worldStore.LoadLevel(dbkey.TheEnd)
	if err != nil {
		if !errors.Is(err, mcdb.ErrNotFound) {
			s.log.Warn("read the End's level key", "err", err)
		}
		return fight, data
	}
	var m map[string]any
	if err := nbt.UnmarshalEncoding(value, &m, nbt.LittleEndian); err != nil {
		s.log.Warn("read the End's level key", "err", err)
		return fight, data
	}
	if d, ok := m[endKeyData].(map[string]any); ok {
		data = d
	}
	if f, ok := data[endKeyDragonFight].(map[string]any); ok {
		fight = f
	}
	return fight, data
}
