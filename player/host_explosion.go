package player

import (
	"fmt"
	"math"
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/nbt"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"

	"github.com/helix-bedrock/helix-data/itemname"
)

// BDS 1.26.60's numbers for an explosion.
const (
	// explosionGrid is the side of the cube of rays; only its faces send one.
	explosionGrid = 16
	// A ray starts at radius*(rand*explosionRandom+explosionBase).
	explosionRandom = 0.6
	explosionBase   = 0.7
	// A ray moves explosionStep at a time, and fades by explosionFade each step.
	explosionStep = 0.3
	explosionFade = 0.22500001
	// A block takes (resistance+resistanceAdd)*resistanceShare from a ray.
	resistanceAdd   = 0.3
	resistanceShare = 0.3
	// sourceCap is what a source's maximum resistance is divided by.
	sourceCap = 5
	// pullBackSteps is how far back along its speed a source inside a block looks for a
	// way out; minSpeed is the length under which a direction counts as none.
	pullBackSteps = 5
	minSpeed      = 0.0001
	// damageMultiplier is in BDS's damage: ((impact^2+impact)/2*7*2r+1)*scale.
	damageMultiplier = 7
	// noDamageScale is the damage scale under which an explosion hurts nothing.
	noDamageScale = 0.00001
	// blastReach makes the box searched for entities one block wider than twice the radius.
	blastReach = 1
	// clipLimit is how many blocks a ray of exposure walks before it gives up.
	clipLimit = 200
	// smokeOdds is one in how many broken blocks the client gets smoke at.
	smokeOdds = 8
	// fireOdds is one in how many air blocks in the blast catch fire.
	fireOdds = 3
	// dropStackStep and dropStackEvery let drops of one explosion pile up further the
	// more kinds there are.
	dropStackStep  = 16
	dropStackEvery = 6
	// noResistance is the default maximum resistance.
	noResistance = math.MaxFloat32

	blastTagRadius = "radius"
	blastTagX      = "originX"
	blastTagY      = "originY"
	blastTagZ      = "originZ"
	blastTagSize   = "size"
	blastTagPos    = "pos%d%c"
	// nbtWrapper is the compound's two bytes in front of a generic event's tags.
	nbtWrapper = 2

	// The damage causes of explosions.
	DamageBlockExplosion  DamageCause = causeBlockBlast
	DamageEntityExplosion DamageCause = causeEntityBlast
)

// ExplosionKind is what set an explosion off. Plugins running their own explosions use
// ExplosionPlugin or a value of their own from ExplosionPluginBase up.
type ExplosionKind uint16

// The kinds of explosion. Only TNT and TNT minecarts explode so far; the rest are named
// so plugins can be written for them now, and are filled in as those are built.
const (
	ExplosionPlugin ExplosionKind = iota
	ExplosionTNT
	ExplosionTNTMinecart
	ExplosionBed
	ExplosionRespawnAnchor
	ExplosionCreeper
	ExplosionEndCrystal
	ExplosionWither
	ExplosionFireball
	// ExplosionWindCharge is a wind charge's burst.
	ExplosionWindCharge
	// ExplosionPluginBase is where plugins' own kinds start.
	ExplosionPluginBase ExplosionKind = 1000
)

// Explosion is an explosion to run, BDS's Explosion. Make one with [NewExplosion], change
// what you like and run it with [Host.Explode]. Vanilla's primed TNT is only one user.
type Explosion struct {
	// Pos is where it starts; Radius how strong it is.
	Pos    mgl32.Vec3
	Radius float32
	// Kind is what set it off.
	Kind ExplosionKind
	// FromBlock says the explosion came from a block: Block is that block's state and
	// BlockPos where it was. For lit TNT this is the TNT block it was lit from, unless
	// it was dispensed, spawned by a plugin or loaded from a save.
	FromBlock bool
	Block     uint32
	BlockPos  cube.Pos
	// Source is what explodes, if anything. It is not hurt, and distances to entities are
	// measured from it. Attacker is the player behind it: who lit the TNT, say.
	Source   *world.Entity
	Attacker *Player
	// Shooter is the mob whose projectile blew up, nil for none: the blast hurts as that
	// mob's, and a wither's never hurts a wither.
	Shooter *Mob
	// Fire sets one in three air blocks in the blast on fire. BreaksBlocks breaks blocks.
	Fire, BreaksBlocks bool
	// AllowUnderwater lets it break blocks and hurt from under water, and lets rays pass
	// through liquids. IgnoreResistance has blocks take nothing from a ray.
	AllowUnderwater, IgnoreResistance bool
	// Underwater says whether it counts as under water; nil works it out from Source or
	// the liquid at Pos.
	Underwater *bool
	// MaxResistance caps what a block takes from a ray when there is a Source (or
	// CapResistance is set), at a fifth.
	MaxResistance float32
	// CapResistance applies MaxResistance without a Source: a projectile's blast, whose
	// source in BDS is the projectile itself.
	CapResistance bool
	// Spares, if set, names blocks the blast never breaks; they keep their full resistance,
	// as BDS's block filter of a wither skull's blast.
	Spares func(block string) bool
	// DamageScale and KnockbackScale scale what entities get.
	DamageScale, KnockbackScale float32
	// FixedDamage, when HasFixedDamage is set, replaces the worked out damage.
	FixedDamage    int32
	HasFixedDamage bool
	// Cause is the damage cause without an Attacker.
	Cause DamageCause
	// Particle is the level event played and Sound the sound.
	Particle int32
	Sound    string
	// DropRadius is what drops decay with, one in this many survive; 0 is Radius.
	DropRadius float32
	// ToggleBlocks has every block its rays reach do what wind does to it (doors open,
	// levers flip, candles go out), BDS's toggles_blocks. NegatesFallDamage clears the fall
	// of everything it pushes, BDS's negates_fall_damage.
	ToggleBlocks, NegatesFallDamage bool
	// launches is set for the wind of an entity (a wind charge), not of an enchantment or effect:
	// a player it hits starts a wind flight (windFlight).
	launches bool
	// byProjectile marks the blast of a projectile (its hit's explode or burst), whose source in
	// BDS is the projectile itself and whose owner is Attacker or Shooter.
	byProjectile bool
}

// actorless reports that BDS hurts with this blast as a block explosion: one with no actor
// behind it. That is one with no source (a bed, a respawn anchor, a command's), or whose source
// is neither a mob nor lit TNT and has no owner; a blast of a mob, of lit TNT or of an owned
// source hurts as an entity explosion.
func (e *Explosion) actorless() bool {
	if e.byProjectile {
		return e.Attacker == nil && e.Shooter == nil
	}
	if e.Source == nil {
		return true
	}
	switch e.Source.Owner().(type) {
	case *Mob, *PrimedTNT:
		return false
	}
	return e.Attacker == nil
}

// NewExplosion returns BDS's defaults for an explosion that breaks blocks.
func NewExplosion(pos mgl32.Vec3, radius float32) *Explosion {
	return &Explosion{
		Pos: pos, Radius: radius, BreaksBlocks: true, MaxResistance: noResistance, DamageScale: 1, KnockbackScale: 1,
		Cause: DamageBlockExplosion, Particle: packet.LevelEventParticlesExplosion, Sound: packet.SoundEventExplode,
	}
}

// ExplodeFunc runs an explosion as BDS does. False if nothing happened.
type ExplodeFunc func(s *Host, r *world.Region, e *Explosion) bool

// ExplosionEvent fires once an explosion knows which blocks it reaches, before anything
// is hurt or broken. Blocks may be changed; Cancel stops the explosion. Runs: owner of
// the explosion's region.
type ExplosionEvent struct {
	Cancellable
	Region    *world.Region
	Explosion *Explosion
	Blocks    []cube.Pos
}

// Keep takes pos out of the blocks the explosion breaks.
func (e *ExplosionEvent) Keep(pos cube.Pos) {
	for i, b := range e.Blocks {
		if b == pos {
			e.Blocks = append(e.Blocks[:i], e.Blocks[i+1:]...)
			return
		}
	}
}

// ExplosionHitEvent fires for each entity an explosion reaches, before it is hurt or
// pushed. Damage and Push may be changed (0 for none); Cancel leaves the entity alone.
// Hurts is false when vanilla would not hurt it at all (a DamageScale of about 0);
// setting it makes Damage count. Runs: owner of the explosion's region.
type ExplosionHitEvent struct {
	Cancellable
	Region    *world.Region
	Explosion *Explosion
	Entity    *world.Entity
	// Player is the entity's player, nil for anything else.
	Player *Player
	Hurts  bool
	Damage float32
	Push   mgl32.Vec3
}

// OnExplosionHit listens to explosions reaching entities.
func OnExplosionHit(s *Setup, fn func(e *ExplosionHitEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.explosionHitEv, fn, p, opts...)
}

// ExplosionStartEvent fires before an explosion does anything at all: before its rays,
// damage, sound or block changes, whatever runs it. Cancel it and nothing happens; its
// source (primed TNT, say) is still used up. Change the explosion to change what it
// does. Runs: owner of the explosion's region.
type ExplosionStartEvent struct {
	Cancellable
	Region    *world.Region
	Explosion *Explosion
}

// OnExplosionStart listens to explosions about to start.
func OnExplosionStart(s *Setup, fn func(e *ExplosionStartEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.explosionStartEv, fn, p, opts...)
}

// OnExplosion listens to explosions.
func OnExplosion(s *Setup, fn func(e *ExplosionEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.explosionEv, fn, p, opts...)
}

// Exploded is a block type's answer to an explosion taking it (BDS's onExploded), called
// after its drops are worked out and before it is removed. Vanilla's TNT lights here.
type Exploded interface {
	Exploded(s *Host, r *world.Region, pos cube.Pos, block uint32, e *Explosion)
}

// Blastable is an entity an explosion reaches: the [world.Entity]'s Owner.
type Blastable interface {
	// BlastBox is the entity's box, false if explosions pass it by.
	BlastBox() (lo, hi mgl32.Vec3, ok bool)
	// BlastHit is the damage it takes. Called even for 0 damage.
	BlastHit(damage float32, src DamageSource)
	// BlastPush adds to its speed.
	BlastPush(push mgl32.Vec3)
}

// Explode runs an explosion. Runs: owner of the region.
func (s *Host) Explode(r *world.Region, e *Explosion) bool {
	if e == nil {
		return false
	}
	if s.game.explosionStartEv.Has() {
		ev := ExplosionStartEvent{Region: r, Explosion: e}
		s.game.explosionStartEv.fire(&ev)
		if ev.Cancelled() {
			return false
		}
	}
	return s.game.sys.Explode(s, r, e)
}

// vanillaExplode matches BDS 1.26.60.
func vanillaExplode(s *Host, r *world.Region, e *Explosion) bool {
	if e.Radius == 0 {
		return false
	}
	underwater := s.explosionUnderwater(r, e)
	if e.Source != nil && s.solidAt(r, world.BlockAt(e.Pos)) {
		s.pullBack(r, e, &underwater)
	}
	var blocks []cube.Pos
	if (e.BreaksBlocks || e.ToggleBlocks) && (!underwater || e.AllowUnderwater) {
		blocks = s.blastRays(r, e)
	}
	if s.game.explosionEv.Has() {
		ev := ExplosionEvent{Region: r, Explosion: e, Blocks: blocks}
		s.game.explosionEv.fire(&ev)
		if ev.Cancelled() {
			return false
		}
		blocks = ev.Blocks
	}
	s.blastEntities(r, e, underwater)
	at := world.BlockAt(e.Pos)
	if e.Radius > 0 {
		playSound(r, at, soundEvent{name: e.Sound, pos: e.Pos, extra: -1}, nil)
		levelEvent(r, at, e.Pos, e.Particle, int32(e.Radius))
	}
	if e.ToggleBlocks {
		// BDS's explode toggles each block before breaking any.
		for _, pos := range blocks {
			s.windToggle(r, pos)
		}
	}
	if !e.BreaksBlocks {
		blocks = nil
	}
	smoke := s.takeBlocks(r, e, blocks)
	if pk := blockExplosionPacket(e, smoke); pk != nil {
		r.Broadcast(at, pk, nil)
	}
	if e.Fire {
		s.lightBlast(r, blocks)
	}
	return true
}

// explosionUnderwater is whether the explosion counts as under water.
func (s *Host) explosionUnderwater(r *world.Region, e *Explosion) bool {
	if e.Underwater != nil {
		return *e.Underwater
	}
	at := e.Pos
	if e.Source != nil {
		at = e.Source.Position()
	}
	return s.waterAt(r, world.BlockAt(at))
}

// waterAt reports water in either layer of pos.
func (s *Host) waterAt(r *world.Region, pos cube.Pos) bool {
	m, _ := liquidAt(s.reg, r, pos)
	return m == registry.MaterialWater
}

// solidAt reports a block of solid material at pos.
func (s *Host) solidAt(r *world.Region, pos cube.Pos) bool {
	b, ok := r.Block(pos, 0)
	return ok && s.reg.Blocks.Properties(b).SolidMaterial
}

// pullBack moves an explosion whose source is inside a block back along the source's
// speed, up to pullBackSteps blocks, or leaves it where it was if none of them is free.
func (s *Host) pullBack(r *world.Region, e *Explosion, underwater *bool) {
	tnt, ok := e.Source.Owner().(*PrimedTNT)
	if !ok {
		return
	}
	length := tnt.vel.Len()
	steps := min(int(math.Ceil(float64(length))), pullBackSteps)
	if steps <= 0 || length < minSpeed {
		return
	}
	dir := tnt.vel.Mul(1 / length)
	at := e.Pos
	for range steps {
		at = at.Sub(dir)
		if !s.solidAt(r, world.BlockAt(at)) {
			e.Pos = at
			*underwater = s.waterAt(r, world.BlockAt(at))
			return
		}
	}
}

// blastRays sends BDS's rays out from the cube's faces and returns the blocks they
// reach, in the order they found them.
func (s *Host) blastRays(r *world.Region, e *Explosion) []cube.Pos {
	seen := map[cube.Pos]struct{}{}
	var out []cube.Pos
	var cc world.ChunkCache
	for x := range explosionGrid {
		for y := range explosionGrid {
			for z := range explosionGrid {
				if !onGridFace(x) && !onGridFace(y) && !onGridFace(z) {
					continue
				}
				dir := mgl32.Vec3{gridUnit(x), gridUnit(y), gridUnit(z)}
				out = s.blastRay(r, &cc, e, dir.Mul(1/dir.Len()), seen, out)
			}
		}
	}
	return out
}

func onGridFace(n int) bool { return n == 0 || n == explosionGrid-1 }

// gridUnit is a place in the grid, as -1 to 1.
func gridUnit(n int) float32 {
	f := float32(n) / (explosionGrid - 1)
	return f + f - 1
}

// blastRay walks one ray until it fades.
func (s *Host) blastRay(r *world.Region, cc *world.ChunkCache, e *Explosion, dir mgl32.Vec3, seen map[cube.Pos]struct{}, out []cube.Pos) []cube.Pos {
	left := (rand.Float32()*explosionRandom + explosionBase) * e.Radius //nolint:gosec // an explosion, not a secret
	return s.walkRay(r, cc, e, dir, left, seen, out)
}

// walkRay walks a ray with strength left until it fades. A step is shorter than a block, so
// a few steps in a row stand in one block: its reads and cost are worked out once per block.
func (s *Host) walkRay(r *world.Region, cc *world.ChunkCache, e *Explosion, dir mgl32.Vec3, left float32, seen map[cube.Pos]struct{}, out []cube.Pos) []cube.Pos {
	blocks := s.reg.Blocks
	at := e.Pos
	var (
		last                 cube.Pos
		have                 bool
		water, solid, spared bool
		cost                 float32
	)
	for left > 0 {
		pos := world.BlockAt(at)
		if !have || pos != last {
			b, ok := r.CachedBlock(cc, pos, 0)
			if !ok {
				break
			}
			last, have = pos, true
			water = false
			if !e.AllowUnderwater {
				if extra, has := r.CachedBlock(cc, pos, 1); has && blocks.Properties(extra).Material == registry.MaterialWater {
					water = true
				}
			}
			props := blocks.Properties(b)
			liquid := props.Material == registry.MaterialWater || props.Material == registry.MaterialLava
			solid = b != blocks.Air() && (!e.AllowUnderwater || !liquid)
			if solid {
				var resistance float32
				if !e.IgnoreResistance {
					resistance = props.ExplosionResistance
				}
				spared = e.Spares != nil && e.Spares(blocks.Name(b))
				if (e.Source != nil || e.CapResistance) && !spared {
					resistance = min(resistance, e.MaxResistance/sourceCap)
				}
				cost = (resistance + resistanceAdd) * resistanceShare
			}
		}
		if water {
			left = 0
		}
		add := e.Fire
		if solid {
			left -= cost
			add = left > 0 && !spared
		}
		if add {
			if _, dup := seen[pos]; !dup {
				seen[pos] = struct{}{}
				out = append(out, pos)
			}
		}
		at = at.Add(dir.Mul(explosionStep))
		left -= explosionFade
	}
	return out
}

// blastEntities hurts and pushes what is near, the source excepted.
func (s *Host) blastEntities(r *world.Region, e *Explosion, underwater bool) {
	reach := 2*e.Radius + blastReach
	x0, x1 := blastEdge(e.Pos[0]-reach), blastEdge(e.Pos[0]+reach)
	y0, y1 := blastEdge(e.Pos[1]-reach), blastEdge(e.Pos[1]+reach)
	z0, z1 := blastEdge(e.Pos[2]-reach), blastEdge(e.Pos[2]+reach)
	center := e.Pos
	if e.Source != nil {
		center = e.Source.Position()
	}
	for _, o := range r.AppendEntitiesIn(nil, x0, z0, x1, z1) {
		target, ok := o.Owner().(Blastable)
		if !ok || o == e.Source {
			continue
		}
		lo, hi, ok := target.BlastBox()
		if !ok || hi[0] < x0 || lo[0] > x1 || hi[1] < y0 || lo[1] > y1 || hi[2] < z0 || lo[2] > z1 {
			continue
		}
		s.blastEntity(r, e, o, target, center, lo, hi, underwater)
	}
}

func blastEdge(f float32) float32 { return float32(math.Floor(float64(f))) }

// blastEntity is one entity's damage and knockback. Players are measured from their
// position, anything else from the near side of its box.
func (s *Host) blastEntity(r *world.Region, e *Explosion, o *world.Entity, target Blastable, center, lo, hi mgl32.Vec3, underwater bool) {
	pos := o.Position()
	dist := mgl32.Vec3{pos[0] - center[0], lo[1] - center[1], pos[2] - center[2]}.Len()
	if _, player := o.Owner().(*Player); !player {
		dist = max(0, dist-(hi[0]-lo[0])/2)
	}
	reach := 2 * e.Radius
	if dist/reach > 1 {
		return
	}
	impact := (1 - dist/reach) * s.exposure(r, e.Pos, lo, hi) * e.KnockbackScale
	hurts, damage := e.damageAt(impact, reach, underwater)
	var push mgl32.Vec3
	dir := pos.Sub(e.Pos)
	if l := dir.Len(); l >= minSpeed && impact != 0 {
		push = dir.Mul(impact / l)
	}
	if s.game.explosionHitEv.Has() {
		p, _ := o.Owner().(*Player)
		ev := ExplosionHitEvent{Region: r, Explosion: e, Entity: o, Player: p, Hurts: hurts, Damage: damage, Push: push}
		s.game.explosionHitEv.fire(&ev)
		if ev.Cancelled() {
			return
		}
		hurts, damage, push = ev.Hurts, ev.Damage, ev.Push
	}
	if hurts {
		src := DamageSource{Cause: e.Cause}
		switch {
		case e.Attacker != nil:
			src = DamageSource{Cause: DamageEntityExplosion, Attacker: e.Attacker}
		case e.Source != nil:
			// A creeper's blast is a mob's hurt, which the difficulty scales.
			if m, ok := e.Source.Owner().(*Mob); ok {
				src.Mob = m.m.Type()
				src.MobPowered = m.m.Flag(flagPowered)
			}
		case e.Shooter != nil:
			src.Mob = e.Shooter.m.Type()
		}
		if _, ok := o.Owner().(*Projectile); ok && e.actorless() {
			// A projectile tells the two apart (Projectile.BlastHit).
			src = DamageSource{Cause: DamageBlockExplosion}
		}
		if m, ok := o.Owner().(*Mob); !ok || e.Shooter == nil || !m.isWither() || !e.Shooter.isWither() {
			target.BlastHit(damage, src)
		}
	}
	if push != (mgl32.Vec3{}) {
		target.BlastPush(push)
	}
	if e.NegatesFallDamage {
		clearFall(o)
		if p, ok := o.Owner().(*Player); ok && e.launches {
			p.move.wind.launch(o.Position()[1])
		}
	}
}

// damageAt is the explosion's damage to an entity it reaches with impact, reach being twice
// its radius: fixed, or BDS's formula, none from a source under water unless allowed.
// hurts is false when the damage scale is too small to hurt at all.
func (e *Explosion) damageAt(impact, reach float32, underwater bool) (hurts bool, damage float32) {
	if float32(math.Abs(float64(e.DamageScale))) <= noDamageScale {
		return false, 0
	}
	damage = float32(e.FixedDamage)
	if !e.HasFixedDamage {
		damage = ((impact*impact+impact)/2*damageMultiplier*reach + 1) * e.DamageScale
	}
	if e.Source != nil && underwater && !e.AllowUnderwater {
		damage = 0
	}
	return true, damage
}

// clearFall takes away the fall distance of a player or mob, so it lands unhurt.
func clearFall(o *world.Entity) {
	switch t := o.Owner().(type) {
	case *Player:
		t.move.fall = 0
	case *Mob:
		t.m.Body().FallDistance = 0
	}
}

// exposure is the share of rays from a grid in the box that reach the explosion.
func (s *Host) exposure(r *world.Region, at, lo, hi mgl32.Vec3) float32 {
	if lo[0] <= at[0] && at[0] <= hi[0] && lo[1] <= at[1] && at[1] <= hi[1] && lo[2] <= at[2] && at[2] <= hi[2] {
		return 1
	}
	size := hi.Sub(lo)
	stepX, stepY, stepZ := exposureStep(size[0]), exposureStep(size[1]), exposureStep(size[2])
	offX, offZ := exposureOffset(stepX), exposureOffset(stepZ)
	var clear, total int
	for fx := float32(0); fx <= 1; fx += stepX {
		for fy := float32(0); fy <= 1; fy += stepY {
			for fz := float32(0); fz <= 1; fz += stepZ {
				from := mgl32.Vec3{size[0]*fx + lo[0] + offX, size[1]*fy + lo[1], size[2]*fz + lo[2] + offZ}
				if !s.rayBlocked(r, from, at) {
					clear++
				}
				total++
			}
		}
	}
	return float32(clear) / float32(total)
}

func exposureStep(size float32) float32 { return 1 / (size + size + 1) }

func exposureOffset(step float32) float32 {
	return (1 - float32(int32(1/step))*step) / 2
}

// rayBlocked walks the blocks from one point to another and reports whether a collision
// box is in the way. Blocks not loaded do not block.
func (s *Host) rayBlocked(r *world.Region, from, to mgl32.Vec3) bool {
	var pos, end, step [3]int
	var next, delta, a, d [3]float64
	for n := range 3 {
		a[n], d[n] = float64(from[n]), float64(to[n]-from[n])
		pos[n], end[n] = itemFloor(from[n]), itemFloor(to[n])
		switch {
		case d[n] > 0:
			step[n], delta[n], next[n] = 1, 1/d[n], (float64(pos[n]+1)-a[n])/d[n]
		case d[n] < 0:
			step[n], delta[n], next[n] = -1, -1/d[n], (float64(pos[n])-a[n])/d[n]
		default:
			next[n] = math.Inf(1)
		}
	}
	for range clipLimit {
		b, ok := r.Block(cube.Pos{pos[0], pos[1], pos[2]}, 0)
		if !ok {
			return false
		}
		for _, box := range s.shapes().At(r, cube.Pos{pos[0], pos[1], pos[2]}, b) {
			if segmentHits(a, d, pos, box) {
				return true
			}
		}
		if pos == end {
			return false
		}
		n := 0
		if next[1] < next[n] {
			n = 1
		}
		if next[2] < next[n] {
			n = 2
		}
		if next[n] > 1 {
			return false
		}
		pos[n] += step[n]
		next[n] += delta[n]
	}
	return false
}

// segmentHits reports whether the segment a+t*d, t in 0..1, passes through a block's box.
func segmentHits(a, d [3]float64, pos [3]int, box registry.Box) bool {
	t0, t1 := 0.0, 1.0
	for n := range 3 {
		lo, hi := float64(pos[n])+float64(box[n]), float64(pos[n])+float64(box[n+3])
		if d[n] == 0 {
			if a[n] < lo || a[n] > hi {
				return false
			}
			continue
		}
		enter, leave := (lo-a[n])/d[n], (hi-a[n])/d[n]
		if enter > leave {
			enter, leave = leave, enter
		}
		t0, t1 = max(t0, enter), min(t1, leave)
		if t0 > t1 {
			return false
		}
	}
	return true
}

// takeBlocks breaks the blocks of the blast and drops what they leave. It returns the
// places the client gets smoke at.
func (s *Host) takeBlocks(r *world.Region, e *Explosion, blocks []cube.Pos) []cube.Pos {
	if !e.BreaksBlocks {
		return nil
	}
	reg := s.reg.Blocks
	air := reg.Air()
	radius := e.Radius
	if e.DropRadius != 0 {
		radius = e.DropRadius
	}
	var smoke []cube.Pos
	var drops, released []blastDrop
	for _, pos := range blocks {
		if rand.IntN(smokeOdds) == 0 { //nolint:gosec // smoke, not a secret
			smoke = append(smoke, pos)
		}
		b, ok := r.Block(pos, 0)
		if !ok || b == air {
			continue
		}
		drops = s.blastDrops(r, b, radius, pos, drops)
		if extra, has := r.Block(pos, 1); has && extra != air {
			drops = s.blastDrops(r, extra, radius, pos, drops)
			r.SetBlock(pos, 1, air)
		}
		if hit, isHit := s.game.blocks.Get()[reg.Name(b)].(Exploded); isHit {
			hit.Exploded(s, r, pos, b, e)
		}
		r.SetBlock(pos, 0, air)
		r.UpdateNeighbours(pos)
		if infestedBlock(reg.Name(b)) {
			released = append(released, blastDrop{pos: pos, block: b})
		}
	}
	if s.rules().DoTileDrops {
		for _, drop := range drops {
			thrown := NewBlockDrop(drop.pos, drop.stack)
			s.spawnItemFor(r, thrown.Stack, thrown.Pos, thrown.Velocity, thrown.PickupDelay, 0)
		}
	}
	for _, d := range released {
		s.releaseSilverfish(r, d.pos, d.block)
	}
	return smoke
}

// blastDrop is a stack an explosion is about to drop, and the position it came from; for an
// infested block that lets out a silverfish, the block instead.
type blastDrop struct {
	stack ItemStack
	pos   cube.Pos
	block uint32
}

// blastDrops adds what a block leaves to the explosion's drops: equal items pile up, as
// high as more kinds of drops allow.
func (s *Host) blastDrops(r *world.Region, block uint32, radius float32, pos cube.Pos, drops []blastDrop) []blastDrop {
	items, _ := s.game.sys.Drops(s, block, &loot.Context{Explosion: true, Radius: radius})
	items = s.blockEntityDrops(r, pos, items)
	for _, it := range items {
		limit := min(int(it.maxStack(s.reg)), dropStackStep*(len(drops)/dropStackEvery)+dropStackStep)
		for i := range drops {
			if it.Count == 0 {
				break
			}
			if !drops[i].stack.stacksWith(it) {
				continue
			}
			moved := min(max(limit-int(drops[i].stack.Count), 0), int(it.Count))
			drops[i].stack.Count += uint8(moved) //nolint:gosec // at most a stack
			it.Count -= uint8(moved)             //nolint:gosec // at most a stack
		}
		if it.Count > 0 {
			drops = append(drops, blastDrop{stack: it, pos: pos})
		}
	}
	return drops
}

// lightBlast sets one in fireOdds of the air blocks in the blast on fire.
func (s *Host) lightBlast(r *world.Region, blocks []cube.Pos) {
	reg := s.reg.Blocks
	fire, ok := reg.Block(blockname.Fire)
	if !ok {
		return
	}
	for _, pos := range blocks {
		if b, has := r.Block(pos, 0); has && b == reg.Air() && rand.IntN(fireOdds) == 0 { //nolint:gosec // fire, not a secret
			r.SetBlock(pos, 0, fire)
			r.UpdateNeighbours(pos)
		}
	}
}

// blockExplosionPacket is what shows smoke at the broken blocks: tags with no compound
// around them.
func blockExplosionPacket(e *Explosion, smoke []cube.Pos) packet.Packet {
	tags := map[string]any{
		blastTagRadius: e.Radius, blastTagX: e.Pos[0], blastTagY: e.Pos[1], blastTagZ: e.Pos[2], blastTagSize: int32(len(smoke)), //nolint:gosec // a few blocks
	}
	for i, pos := range smoke {
		tags[fmt.Sprintf(blastTagPos, i, 'x')] = float32(pos[0])
		tags[fmt.Sprintf(blastTagPos, i, 'y')] = float32(pos[1])
		tags[fmt.Sprintf(blastTagPos, i, 'z')] = float32(pos[2])
	}
	data, err := nbt.MarshalEncoding(tags, nbt.NetworkLittleEndian)
	if err != nil || len(data) <= nbtWrapper {
		return nil
	}
	return &packet.LevelEventGeneric{EventID: packet.LevelEventParticlesBlockExplosion, SerialisedEventData: data[nbtWrapper : len(data)-1]}
}

// BlastBox is the player's body, unless spectating. Runs: the player's region.
func (p *Player) BlastBox() (lo, hi mgl32.Vec3, ok bool) {
	mode := p.gameMode
	if mode == GameModeDefault {
		mode = p.s.level.GameMode
	}
	if p.entity == nil || p.dead() || mode == GameModeSpectator {
		return lo, hi, false
	}
	at := p.entity.Position()
	lo = mgl32.Vec3{at[0] - playerHalfWidth, at[1] - posHeight, at[2] - playerHalfWidth}
	return lo, mgl32.Vec3{at[0] + playerHalfWidth, lo[1] + playerHeight, at[2] + playerHalfWidth}, true
}

// BlastHit hurts the player.
func (p *Player) BlastHit(damage float32, src DamageSource) { p.s.game.sys.Hurt(p, damage, src) }

// BlastPush adds to the player's speed: nothing at full knockback resistance.
func (p *Player) BlastPush(push mgl32.Vec3) {
	if p.attributes.get(attrKnockbackResistance) >= 1 {
		return
	}
	p.move.velocity = p.move.velocity.Add(push)
	p.send(&packet.SetActorMotion{EntityRuntimeID: p.runtimeID, Velocity: p.move.velocity, Tick: p.entity.Tick()})
	p.flush()
}

// BlastBox is the item's box.
func (i *ItemActor) BlastBox() (lo, hi mgl32.Vec3, ok bool) {
	if i.taken || i.entity == nil {
		return lo, hi, false
	}
	at := i.entity.Position()
	half := mgl32.Vec3{itemHalfSize, itemHalfSize, itemHalfSize}
	return at.Sub(half), at.Add(half), true
}

// BlastHit takes from the item's health, and it is gone at none left. An item that is
// not explodable takes nothing.
func (i *ItemActor) BlastHit(damage float32, _ DamageSource) {
	if i.stack.Name == itemname.NetherStar {
		return
	}
	i.health -= int32(damage)
	if i.health <= 0 {
		i.taken = true
		i.spillStored(i.entity)
		i.entity.Remove()
	}
}

// BlastPush adds to the item's speed.
func (i *ItemActor) BlastPush(push mgl32.Vec3) {
	if i.taken {
		return
	}
	i.vel = i.vel.Add(push)
	pushed(i.entity, i.vel)
}

// BlastBox is the orb's box.
func (o *XPOrb) BlastBox() (lo, hi mgl32.Vec3, ok bool) {
	if o.taken || o.body.entity == nil {
		return lo, hi, false
	}
	at := o.body.entity.Position()
	half := mgl32.Vec3{itemHalfSize, itemHalfSize, itemHalfSize}
	return at.Sub(half), at.Add(half), true
}

// BlastHit takes from the orb's health, for what BDS's orbs take damage from: of
// explosions, only those an entity caused.
func (o *XPOrb) BlastHit(damage float32, src DamageSource) {
	if src.Cause != DamageEntityExplosion {
		return
	}
	o.health -= int32(damage)
	if o.health <= 0 {
		o.taken = true
		o.body.entity.Remove()
	}
}

// BlastPush adds to the orb's speed.
func (o *XPOrb) BlastPush(push mgl32.Vec3) {
	if o.taken {
		return
	}
	o.body.vel = o.body.vel.Add(push)
	pushed(o.body.entity, o.body.vel)
}

// pushed tells those who see an entity its new speed.
func pushed(e *world.Entity, vel mgl32.Vec3) {
	e.Send(&packet.SetActorMotion{EntityRuntimeID: e.RuntimeID(), Velocity: vel, Tick: e.Tick()})
}
