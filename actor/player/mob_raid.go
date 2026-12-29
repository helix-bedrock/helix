package player

import (
	"math"
	"math/rand/v2"

	"github.com/helix-bedrock/helix/server/registry"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix/game/raid"
	"github.com/helix-bedrock/helix/game/village"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// A village's raid (package village keeps and ticks it) as the Host runs it: where a wave
// comes in, its mobs, the bells, the heroes' reward and the events for plugins. The player's
// side, the omen and the bar, is in player_raid.go.

// RaidStartEvent fires when a raid is about to begin on a village. Cancelled, it does not;
// the omen that called it is spent either way. Runs: the region of the player who called it.
type RaidStartEvent struct {
	Cancellable
	// Region is where the player who called the raid is.
	Region *world.Region
	// Raid is the raid that would begin.
	Raid village.RaidView
}

// OnRaidStart listens to raids beginning.
func OnRaidStart(s *Setup, fn func(e *RaidStartEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.raidStartEv, fn, p, opts...)
}

// RaidWaveEvent fires when a wave of a raid has come in; each of its mobs has fired its own
// MobSpawnEvent before. Runs: the region with the village's centre.
type RaidWaveEvent struct {
	// Region is where the village is.
	Region *world.Region
	// Raid is the raid with the wave.
	Raid village.RaidView
}

// OnRaidWave listens to waves of raids coming in.
func OnRaidWave(s *Setup, fn func(e *RaidWaveEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.raidWaveEv, fn, p, opts...)
}

// RaidEndEvent fires when a raid was won, lost or given up. Runs: the region with the
// village's centre.
type RaidEndEvent struct {
	// Region is where the village is.
	Region *world.Region
	// Raid is the raid; its Status is raid.Ongoing for one that was given up.
	Raid village.RaidView
	// Heroes are the unique IDs of the players who killed a raider.
	Heroes []int64
}

// OnRaidEnd listens to raids ending.
func OnRaidEnd(s *Setup, fn func(e *RaidEndEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.raidEndEv, fn, p, opts...)
}

// How a place for a wave is looked for, in blocks and tries.
const (
	// raidPlaceTries is how many points each way of looking tries.
	raidPlaceTries = 10
	// raidSpotTries is how many spots near a point are tried, raidSpotReach blocks either
	// way of it for a wave's place, and raidMobReach blocks for each of its mobs.
	raidSpotTries, raidSpotReach, raidMobReach = 10, 8, 4
	// raidPlayerNear and raidPlayerSpread are how far from the player a wave comes in that
	// is looked for around one: at least the first, and up to the second more.
	raidPlayerNear, raidPlayerSpread = 32, 16
)

// raidSearch is one way of looking for a place around the village.
type raidSearch struct {
	// distance and scale move the point away from the village's centre: from its outline,
	// scale times as far out and distance blocks more, or without outline distance times
	// scale blocks from the centre.
	distance, scale float32
	outline         bool
	// surface puts the point on the ground under the sky; without it, it is as high as the
	// village's centre.
	surface bool
	// player looks around the player nearest the village instead.
	player bool
}

// raidSearches are the ways in the order they are tried.
var raidSearches = [raid.Attempts]raidSearch{
	{distance: 16, scale: 1, outline: true},
	{player: true},
	{distance: 0, scale: 1, outline: true},
	{distance: 1, scale: 0.5},
	{distance: 8, scale: 1},
	{distance: 8, scale: 1, surface: true},
}

// Difficulty is the world's difficulty.
func (e villageEnv) Difficulty() int32 { return e.v.s.Difficulty() }

// RaidStarting asks the RaidStartEvent listeners.
func (e villageEnv) RaidStarting(r *world.Region, v village.RaidView) bool {
	ev := &e.v.s.game.raidStartEv
	if !ev.Has() {
		return true
	}
	start := RaidStartEvent{Region: r, Raid: v}
	ev.fire(&start)
	return !start.Cancelled()
}

// RaidPlace looks for where a wave comes in: a spot a mob can stand on, with a player near.
func (e villageEnv) RaidPlace(r *world.Region, attempt int, box behavior.Box) (raid.Pos, bool) {
	how := raidSearches[attempt]
	centre := mglVec(box.Min).Add(mglVec(box.Max)).Mul(0.5)
	var from mgl32.Vec3
	if how.player {
		var ok bool
		if _, from, ok = e.v.s.nearestPlayer(r, centre, math.MaxFloat32); !ok {
			return raid.Pos{}, false
		}
	}
	for range raidPlaceTries {
		at := how.point(r.Rand(), box, centre)
		if how.player {
			at = awayFrom(r.Rand(), from, centre)
		}
		if how.surface {
			y, ok := r.Height(int(math.Floor(float64(at[0]))), int(math.Floor(float64(at[2]))))
			if !ok {
				continue
			}
			at[1] = float32(y)
		}
		spot, ok := e.v.s.raidSpot(r, world.BlockAt(at), raidSpotReach)
		if !ok {
			continue
		}
		if _, _, near := e.v.s.nearestPlayer(r, blockVec(spot), raid.PlayerRange); near {
			return raid.Pos{X: float32(spot[0]), Y: float32(spot[1]), Z: float32(spot[2])}, true
		}
	}
	return raid.Pos{}, false
}

// point is a random point by the search around the village in box.
func (how raidSearch) point(rnd *rand.Rand, box behavior.Box, centre mgl32.Vec3) mgl32.Vec3 {
	w, d := box.Max.X-box.Min.X, box.Max.Z-box.Min.Z
	// A point on the outline, walked along its four sides.
	out := mgl32.Vec3{0, 0, 0}
	switch at := rnd.Float32() * 2 * (w + d); {
	case at <= w:
		out[0], out[2] = box.Min.X+at, box.Max.Z
	case at <= w+d:
		out[0], out[2] = box.Max.X, box.Max.Z-(at-w)
	case at <= 2*w+d:
		out[0], out[2] = box.Max.X-(at-w-d), box.Min.Z
	default:
		out[0], out[2] = box.Min.X, box.Min.Z+(at-2*w-d)
	}
	out = mgl32.Vec3{out[0] - centre[0], 0, out[2] - centre[2]}
	unit := mgl32.Vec3{}
	if out.Len() > 0 {
		unit = out.Normalize()
	}
	if how.outline {
		return centre.Add(out.Mul(how.scale)).Add(unit.Mul(how.distance))
	}
	return centre.Add(unit.Mul(how.distance * how.scale))
}

// awayFrom is a random point around a player at feet, on the side away from the village's
// centre and as high as that.
func awayFrom(rnd *rand.Rand, feet, centre mgl32.Vec3) mgl32.Vec3 {
	far := raidPlayerNear + rnd.Float32()*raidPlayerSpread
	sin, cos := math.Sincos(rnd.Float64() * 2 * math.Pi)
	off := mgl32.Vec3{float32(cos) * far, 0, float32(sin) * far}
	out := mgl32.Vec3{feet[0] - centre[0], 0, feet[2] - centre[2]}
	if out.Len() > 0 {
		out = out.Normalize()
		if d := off.Dot(out); d < 0 {
			off = off.Sub(out.Mul(2 * d))
		}
	}
	return mgl32.Vec3{feet[0] + off[0], centre[1], feet[2] + off[2]}
}

// raidSpot is a random block up to reach blocks either way of at to stand in: ground that is no leaves with two free
// blocks over it, looked for down and then up from each random block.
func (s *Host) raidSpot(r *world.Region, at cube.Pos, reach int) (cube.Pos, bool) {
	step := func() int { return r.Rand().IntN(2*reach+1) - reach }
	for range raidSpotTries {
		p := cube.Pos{at[0] + step(), at[1] + step(), at[2] + step()}
		for y := p[1]; y >= p[1]-reach-1; y-- {
			if g := (cube.Pos{p[0], y, p[2]}); s.raidGround(r, g) {
				return cube.Pos{p[0], y + 1, p[2]}, true
			}
		}
		for y := p[1] + 1; y <= p[1]+reach; y++ {
			if g := (cube.Pos{p[0], y, p[2]}); s.raidGround(r, g) {
				return cube.Pos{p[0], y + 1, p[2]}, true
			}
		}
	}
	return cube.Pos{}, false
}

// raidGround reports a block to stand on that is no leaves, with two free blocks over it.
func (s *Host) raidGround(r *world.Region, p cube.Pos) bool {
	b, ok := r.Block(p, 0)
	if !ok || !s.standable(r, p) || s.reg.Blocks.Properties(b).Material == registry.MaterialLeaves {
		return false
	}
	for up := 1; up <= 2; up++ {
		over := cube.Pos{p[0], p[1] + up, p[2]}
		if _, ok := r.Block(over, 0); !ok || s.standable(r, over) {
			return false
		}
	}
	return true
}

// nearestPlayer is the player of r's dimension nearest at and where they are, within limit blocks:
// spectators are left out, and so are the dead in r. Players of other regions count, as they
// were at the end of their last tick, since a raided village may lie at a region's edge.
// Runs: owner of r.
func (s *Host) nearestPlayer(r *world.Region, at mgl32.Vec3, limit float32) (near *Player, feet mgl32.Vec3, ok bool) {
	for _, p := range s.Online() {
		seen := p.State()
		if p.inRegion(r) {
			if p.dead() {
				continue
			}
			seen.Region, seen.Position, seen.GameMode = r, p.feet(), p.gameMode
		}
		if seen.Region == nil || seen.Region.Dimension() != r.Dimension() || seen.GameMode == packet.GameTypeSpectator {
			continue
		}
		if d := seen.Position.Sub(at).Len(); d <= limit {
			near, feet, limit, ok = p, seen.Position, d, true
		}
	}
	return near, feet, ok
}

// RaidWave spawns the wave's herds around the place, each mob on a spot of its own, all looking
// the same way: BDS puts them on whole coordinates without a turn.
func (e villageEnv) RaidWave(r *world.Region, v village.RaidView, at raid.Pos) []village.Raider {
	var wave []village.Raider
	s := e.v.s
	over := world.BlockAt(mgl32.Vec3{at.X, at.Y + 1, at.Z})
	for _, h := range s.raidGroups.Wave(v.Wave) {
		n := h.Min + r.Rand().Int32N(h.Max-h.Min+1)
		for range n {
			spot, ok := s.raidSpot(r, over, raidMobReach)
			if !ok {
				spot = over
			}
			pos := mgl32.Vec3{float32(spot[0]), float32(spot[1]), float32(spot[2])}
			o, ok := s.newMob(h.Type, pos, 0, definition.InitEvent, h.Event)
			if !ok {
				continue
			}
			o.m.Ready(r)
			o.m.SetVillageID(v.Village)
			if !o.spawn(r, SpawnRaid) {
				continue
			}
			wave = append(wave, village.Raider{ID: o.m.ID(), Health: o.m.HealthValue()})
			for _, id := range o.m.Riders() {
				if rider, ok := s.entityByID(r, id).(*Mob); ok {
					rider.m.SetVillageID(v.Village)
					wave = append(wave, village.Raider{ID: id, Health: rider.m.HealthValue()})
				}
			}
		}
	}
	return wave
}

// RaidSpawned tells the players in the raided area and the plugins of a wave.
func (e villageEnv) RaidSpawned(r *world.Region, v village.RaidView) {
	e.raidFact(r, v)
	if ev := &e.v.s.game.raidWaveEv; ev.Has() {
		ev.fire(&RaidWaveEvent{Region: r, Raid: v})
	}
}

// RaidEnded gives the heroes of a won raid their effect, tells the players in the raided area,
// whose screens show it too, and the plugins.
func (e villageEnv) RaidEnded(r *world.Region, v village.RaidView, heroes []int64) {
	s := e.v.s
	if v.Status == raid.Won {
		for _, id := range heroes {
			if p := s.onlineByUniqueID(id); p != nil {
				p.Run(func(p *Player) { p.GiveEffect(ActiveEffect{ID: EffectVillageHero, Duration: raid.HeroTicks}) })
			}
		}
		e.raidFact(r, v)
		s.inRaid(r.Dimension(), v, func(p *Player) {
			p.send(&packet.OnScreenTextureAnimation{AnimationType: uint32(EffectVillageHero)})
		})
	}
	if ev := &s.game.raidEndEv; ev.Has() {
		ev.fire(&RaidEndEvent{Region: r, Raid: v, Heroes: heroes})
	}
}

// raidFact tells the clients in the raided area how far the raid is.
func (e villageEnv) raidFact(r *world.Region, v village.RaidView) {
	e.v.s.inRaid(r.Dimension(), v, func(p *Player) {
		p.sendFact(&protocol.RaidUpdateEvent{
			CurrentRaidWave: int32(v.Wave), TotalRaidWaves: int32(v.Waves), WonRaid: v.Status == raid.Won,
		})
	})
}

// inRaid runs fn on each player in the raided area of d, in the player's own region.
func (s *Host) inRaid(d *world.Dimension, v village.RaidView, fn func(p *Player)) {
	s.playersIn(d, v.Area, fn)
}

// playersIn runs fn on each player with its feet in area of d, in the player's own region.
func (s *Host) playersIn(d *world.Dimension, area behavior.Box, fn func(p *Player)) {
	for _, p := range s.Online() {
		p.Run(func(p *Player) {
			if p.entity == nil {
				return
			}
			if r := p.entity.Region(); r != nil && r.Dimension() == d && village.Within(area, vec(p.feet())) {
				fn(p)
			}
		})
	}
}

// RaidAlarm gives the players in area Sound the Alarm for a bell that warned a raided village.
func (e villageEnv) RaidAlarm(r *world.Region, area behavior.Box, first func(player int64) bool) {
	e.v.s.playersIn(r.Dimension(), area, func(p *Player) {
		if first(p.uniqueID) {
			p.awardAchievement(protocol.AchievementSoundTheAlarm)
		}
	})
}

// RemoveMob takes a raider out of the world.
func (e villageEnv) RemoveMob(r *world.Region, id behavior.ID) {
	for _, o := range r.AppendEntities(nil) {
		if m, ok := o.Owner().(*Mob); ok && m.m.ID() == id && !m.gone {
			m.remove(o)
			return
		}
	}
}

// RingBell swings the bell at pos a random way.
func (e villageEnv) RingBell(r *world.Region, pos cube.Pos) {
	swing := e.v.s.circuits.SwingBell
	if swing == nil {
		return
	}
	if b, ok := r.Block(pos, 0); ok {
		swing(r, pos, b, r.Rand().Int32N(bellWays))
	}
}

// bellWays is how many ways a bell swings.
const bellWays = 4

// leaveVillage tells the mob's village that it is gone, killed by the player by (nil for
// none). A mob that is no dweller has no village. Runs: r's tick.
func (m *Mob) leaveVillage(r *world.Region, by *Player) {
	if r == nil || m.s.villages == nil || !m.m.IsDweller() {
		return
	}
	var id int64
	if by != nil {
		id = by.uniqueID
	}
	if mgr := m.s.villages.Manager(r); mgr != nil {
		mgr.Died(m.m.ID(), id)
	}
}
