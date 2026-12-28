package player

import (
	"fmt"
	"math"
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/spawn"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/game/particle"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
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
	// blastReach makes the box searched for entities one block wider than twice the radius.
	blastReach = 1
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
	// SourceAt is where Source is for those distances; nil is where it is now. BDS sets TNT off
	// where its last move began.
	SourceAt *mgl32.Vec3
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
	// projectile is the type of that projectile, "" for any other blast.
	projectile string
}

// blastBy is the type of what blew up: the projectile, else the mob that is the Source; "" for
// anything else.
func (e *Explosion) blastBy() string {
	if e.projectile != "" {
		return e.projectile
	}
	if e.Source != nil {
		if m, ok := e.Source.Owner().(*Mob); ok {
			return m.m.Type()
		}
	}
	return ""
}

// sourced reports that the blast has something that blew up: a Source, or the projectile of a
// projectile's blast.
func (e *Explosion) sourced() bool { return e.Source != nil || e.byProjectile }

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

// solidBlocking reports the block id as both solid and blocking, by the flags the natural spawner has of it.
func (s *Host) solidBlocking(id uint32) bool {
	sg := s.spawning
	return sg != nil && sg.blocks.Block(id).Flags&spawn.FlagSolidBlocking != 0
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
		limit := min(int(it.MaxStack(s.reg)), dropStackStep*(len(drops)/dropStackEvery)+dropStackStep)
		for i := range drops {
			if it.Count == 0 {
				break
			}
			if !drops[i].stack.StacksWith(it) {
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
func blockExplosionPacket(e *Explosion, smoke []cube.Pos) *packet.LevelEventGeneric {
	tags := map[string]any{
		blastTagRadius: e.Radius, blastTagX: e.Pos[0], blastTagY: e.Pos[1], blastTagZ: e.Pos[2], blastTagSize: int32(len(smoke)), //nolint:gosec // a few blocks
	}
	for i, pos := range smoke {
		tags[fmt.Sprintf(blastTagPos, i, 'x')] = float32(pos[0])
		tags[fmt.Sprintf(blastTagPos, i, 'y')] = float32(pos[1])
		tags[fmt.Sprintf(blastTagPos, i, 'z')] = float32(pos[2])
	}
	return particle.Generic(packet.LevelEventParticlesBlockExplosion, tags)
}
