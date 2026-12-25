package player

import (
	"cmp"
	"fmt"
	"image/color"
	"slices"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/spawn"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
)

// Spawn tracking: the natural spawner (the entity library's spawn package) tells a region's
// spawnLog of every attempt it makes and how it ended (spawn.Tracker), but only while
// someone watches the region: the spawns debug view or /debug spawns stats. A region no one
// watches gives its spawner a nil Tracker and pays nothing more. The log keeps the newest
// spawnLogSize attempts in a ring, for the view's markers, and per-second counts over the
// last minute, for the stats; it never allocates once made. It belongs to the region, so a
// region that merges or splits starts a new one.
//
// Spawns view (the "spawns" debug view, debug_view.go, on a debug shape set): each mob the
// spawner added within range gets a small green box where it spawned and its type above,
// for spawnShowTicks; each refused attempt a small red box with the spawner's reason (and
// the mob it tried, if it picked one), the newest spawnFailShown of them for spawnFailTicks.

const (
	// spawnLogSize is how many attempts a region's log keeps for the view's markers.
	spawnLogSize = 1024
	// spawnStatSeconds is how many seconds of counts the log keeps for the stats.
	spawnStatSeconds = 60
	// spawnWatchTicks is how long, in ticks, the log keeps being filled after it was last
	// read.
	spawnWatchTicks = 40
	// spawnShowTicks is how long a spawn's marker stays, in ticks (5 seconds).
	spawnShowTicks = 100
	// spawnFailTicks is how long a refused attempt's marker stays, in ticks (3 seconds).
	spawnFailTicks = 60
	// spawnFailShown is how many refused attempts the view shows at once, newest first.
	spawnFailShown = 20
	// spawnBox and spawnFailBox are the sizes of a spawn's and a refusal's box, in blocks.
	spawnBox     = 0.5
	spawnFailBox = 0.3
	// spawnTextAbove is how high above the spot's block bottom a marker's text is.
	spawnTextAbove = 1.1
	// spawnTextScale is the size of a marker's text.
	spawnTextScale = 0.6
	// spawnsName is the spawns view's name in DebugViews.
	spawnsName = "spawns"
)

const (
	// spawnTagBox, spawnTagText, spawnTagFailBox and spawnTagFailText are the spawns view's
	// shape tags (debugKey.tag) of a spawn's box and text and a refusal's box and text.
	spawnTagBox uint8 = iota + 1
	spawnTagText
	spawnTagFailBox
	spawnTagFailText
)

var (
	// spawnColour is a spawn marker's colour, spawnFailColour a refusal's.
	spawnColour     = color.RGBA{R: 85, G: 255, B: 85, A: 255}
	spawnFailColour = color.RGBA{R: 255, G: 85, B: 85, A: 255}
)

// spawnRecord is one attempt in a region's log.
type spawnRecord struct {
	// tick is the world tick of the attempt.
	tick int64
	// x, y and z are the block the mob would stand in.
	x, y, z int32
	// id is the entity tried (the spawn rule's own string), empty when no rule was picked.
	id string
	// outcome is how the attempt ended.
	outcome spawn.Outcome
}

// spawnSecond is the counts of one second of attempts.
type spawnSecond struct {
	// second is the world tick / 20 these counts are of.
	second int64
	// spawned counts the mobs added, by pool.
	spawned [spawn.NumPools]int32
	// fails counts the refused attempts, by outcome.
	fails [spawn.NumOutcomes]int32
}

// spawnLog is a region's record of the spawner's attempts (spawn.Tracker).
type spawnLog struct {
	// recs is the ring of the newest attempts; the newest is recs[(n-1)%spawnLogSize].
	recs [spawnLogSize]spawnRecord
	// n counts the attempts ever recorded.
	n uint64
	// now is the world tick of the attempts being recorded, set by at.
	now int64
	// since is the world tick recording started.
	since int64
	// seconds are the last spawnStatSeconds seconds' counts, by second % spawnStatSeconds.
	seconds [spawnStatSeconds]spawnSecond
}

// at readies the log for attempts in the world tick.
func (l *spawnLog) at(tick int64) {
	l.now = tick
	sec := tick / 20
	if b := &l.seconds[sec%spawnStatSeconds]; b.second != sec {
		*b = spawnSecond{second: sec}
	}
}

// Track records one attempt (spawn.Tracker). Runs: the region's spawner.
func (l *spawnLog) Track(x, y, z int32, id string, pool spawn.Pool, o spawn.Outcome) {
	l.recs[l.n%spawnLogSize] = spawnRecord{tick: l.now, x: x, y: y, z: z, id: id, outcome: o}
	l.n++
	b := &l.seconds[(l.now/20)%spawnStatSeconds]
	switch {
	case o == spawn.Spawned && pool >= 0 && int(pool) < spawn.NumPools:
		b.spawned[pool]++
	case o != spawn.Spawned && o < spawn.NumOutcomes:
		b.fails[o]++
	}
}

// watchSpawns is the region's spawn log, made the first time, and keeps it filled for
// spawnWatchTicks more; nil when natural spawning is not set up. Runs: owner of the region.
func (s *Host) watchSpawns(r *world.Region) *spawnLog {
	rs := s.regionSpawnState(r)
	if rs == nil {
		return nil
	}
	now := r.CurrentTick()
	if rs.log == nil {
		rs.log = &spawnLog{since: now}
		rs.log.at(now)
	}
	rs.watched = now + spawnWatchTicks
	return rs.log
}

// spawnMobName is a spawn rule identifier as a marker shows it: without "minecraft:" and
// without a "<event>" it starts with.
func spawnMobName(id string) string {
	id = strings.TrimPrefix(id, "minecraft:")
	if i := strings.IndexByte(id, '<'); i > 0 {
		id = id[:i]
	}
	return id
}

// spawnView is the spawns debug view of one player.
type spawnView struct {
	debugShapeSet
	// s is the host whose spawner is watched.
	s *Host
	// at is the refresh's player position, for distances.
	at mgl32.Vec3
	// things is the gather's list being filled.
	things []debugThing
	// text is reused to build labels.
	text []byte
}

// gather wants the markers of the attempts in the player's region within radius chunks of
// the player's chunk, newest first.
func (v *spawnView) gather(m *debugViews, r *world.Region, at mgl32.Vec3, radius float32, dst []debugThing) []debugThing {
	v.reset()
	log := v.s.watchSpawns(r)
	if log == nil {
		return dst
	}
	v.at, v.things = at, dst
	n := int32(radius)
	cx, cz := m.chunk[0], m.chunk[1]
	now := r.CurrentTick()
	fails := 0
	for i := range min(log.n, spawnLogSize) {
		seq := log.n - 1 - i
		rec := &log.recs[seq%spawnLogSize]
		age := now - rec.tick
		if age > spawnShowTicks {
			// The ring is in time order: everything older is past too.
			break
		}
		if dx, dz := rec.x>>4-cx, rec.z>>4-cz; dx < -n || dx > n || dz < -n || dz > n {
			continue
		}
		if rec.outcome == spawn.Spawned {
			v.spawned(seq, rec)
			continue
		}
		if fails < spawnFailShown && age <= spawnFailTicks {
			fails++
			v.refused(seq, rec)
		}
	}
	dst, v.things = v.things, nil
	return dst
}

// spawnKey is the key of a marker shape of the attempt numbered seq.
func spawnKey(tag uint8, seq uint64) debugKey {
	return debugKey{tag: tag, x: int32(seq), y: int32(seq >> 32)} //nolint:gosec // the two halves of the number
}

// spawned wants a spawn's green box and its type.
func (v *spawnView) spawned(seq uint64, rec *spawnRecord) {
	base := mgl32.Vec3{float32(rec.x) + 0.5, float32(rec.y), float32(rec.z) + 0.5}
	v.things = v.add(spawnKey(spawnTagBox, seq), debugShape{kind: protocol.PrimitiveShapeBox, at: base.Add(mgl32.Vec3{0, spawnBox / 2, 0}), size: mgl32.Vec3{spawnBox, spawnBox, spawnBox}, colour: spawnColour}, v.at, v.things)
	v.text = append(append(v.text[:0], "§a"...), spawnMobName(rec.id)...)
	v.label(spawnKey(spawnTagText, seq), base)
}

// refused wants a refusal's red box and its reason, with the mob tried under it.
func (v *spawnView) refused(seq uint64, rec *spawnRecord) {
	base := mgl32.Vec3{float32(rec.x) + 0.5, float32(rec.y), float32(rec.z) + 0.5}
	v.things = v.add(spawnKey(spawnTagFailBox, seq), debugShape{kind: protocol.PrimitiveShapeBox, at: base.Add(mgl32.Vec3{0, spawnFailBox / 2, 0}), size: mgl32.Vec3{spawnFailBox, spawnFailBox, spawnFailBox}, colour: spawnFailColour}, v.at, v.things)
	v.text = append(append(v.text[:0], "§c"...), rec.outcome.String()...)
	if rec.id != "" {
		v.text = append(append(v.text, "\n§f"...), spawnMobName(rec.id)...)
	}
	v.label(spawnKey(spawnTagFailText, seq), base)
}

// label wants the text in v.text above base, facing the player. The text is made a string
// only when it changed.
func (v *spawnView) label(key debugKey, base mgl32.Vec3) {
	text := ""
	if s := v.shown[key]; s != nil && s.shape.text == string(v.text) {
		text = s.shape.text
	} else {
		text = string(v.text)
	}
	v.things = v.add(key, debugShape{kind: protocol.PrimitiveShapeText, at: base.Add(mgl32.Vec3{0, spawnTextAbove, 0}), colour: hitboxColour, text: text, scale: spawnTextScale}, v.at, v.things)
}

// SpawnStats says what the natural spawner did in the player's region over the last minute:
// the mobs it spawned by pool, the mobs now in the 9 by 9 chunks around the player against
// the caps of the player's dimension (surface and underground, as the spawner counts them),
// and its most common reasons for refusing. The region starts recording when first asked
// (the spawns view asks too), so the first answer covers only the time since. Runs: the
// player's region.
func (p *Player) SpawnStats() string {
	if p.entity == nil || p.entity.Region() == nil {
		return "Not in a world."
	}
	r := p.entity.Region()
	s := p.s
	log := s.watchSpawns(r)
	rs := s.regionSpawnState(r)
	if log == nil || rs == nil {
		return "Natural spawning is not set up on this server."
	}
	now := r.CurrentTick()
	sec := now / 20
	var spawned [spawn.NumPools]int32
	var fails [spawn.NumOutcomes]int32
	for i := range log.seconds {
		b := &log.seconds[i]
		if b.second > sec-spawnStatSeconds && b.second <= sec {
			for j, n := range b.spawned {
				spawned[j] += n
			}
			for j, n := range b.fails {
				fails[j] += n
			}
		}
	}
	var b strings.Builder
	secs := min((now-log.since)/20, spawnStatSeconds)
	fmt.Fprintf(&b, "§eSpawning in your region, last %d s", secs)
	if !rs.lv.MobSpawning {
		b.WriteString(" §c(doMobSpawning is off)")
	}
	b.WriteString("\n§7Spawned by pool:§r")
	var counts [2][spawn.NumPools]int32
	feet := world.BlockAt(p.feet())
	cx, cz := int32(feet[0]>>4), int32(feet[2]>>4) //nolint:gosec // block coordinates fit int32 chunks
	rs.w.Mobs(cx-4, cz-4, cx+4, cz+4, func(id string, surface bool) {
		if pool := s.spawning.sp.Pool(id); pool >= 0 && int(pool) < spawn.NumPools {
			counts[surfaceIdx(surface)][pool]++
		}
	})
	rs.done()
	under, surf := spawn.Caps(rs.lv.Dimension, false), spawn.Caps(rs.lv.Dimension, true)
	for i := range spawn.NumPools {
		fmt.Fprintf(&b, "\n %s: §a%d§r spawned · surface %d/%d · underground %d/%d", spawn.Pool(i), spawned[i], counts[1][i], surf[i], counts[0][i], under[i]) //nolint:gosec // a pool index
	}
	type reason struct {
		o spawn.Outcome
		n int32
	}
	var top []reason
	for o, n := range fails {
		if n > 0 {
			top = append(top, reason{spawn.Outcome(o), n}) //nolint:gosec // an outcome index
		}
	}
	slices.SortFunc(top, func(a, b reason) int { return cmp.Compare(b.n, a.n) })
	b.WriteString("\n§7Top fail reasons:§r")
	if len(top) == 0 {
		b.WriteString(" none yet")
	}
	for _, t := range top[:min(len(top), 6)] {
		fmt.Fprintf(&b, "\n §c%s§r: %d", t.o, t.n)
	}
	return b.String()
}

// surfaceIdx is the index of the surface or underground counts: 1 for surface.
func surfaceIdx(surface bool) int {
	if surface {
		return 1
	}
	return 0
}
