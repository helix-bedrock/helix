// Package wither is the wither's own numbers and rules, as BDS's wither has them: the boss that runs in
// the engine (its charge-up, heads, volleys, charge, flight and death), the blocks it breaks and is
// built of, and what it shares with its goals, the dash and the tally of who hurt it how much.
//
// API: internal (one mob's own state; actor/mob is the way to a wither).
package wither

import (
	"math"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/difficulty"
	"github.com/helix-bedrock/helix-data/entityname"

	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/protocol"
)

const (
	// SpawnTicks is how long a new wither charges up.
	SpawnTicks = 200
	// DeathTicks is how long its death takes.
	DeathTicks = 200
	// BlastPower is the power of its blasts: charged up, landed and dead.
	BlastPower = 7
	// BlastDamage scales the hurt of its own blasts: none, as measured on BDS 1.26.70, where neither
	// the blast at the end of its charge-up nor the one it lands with hurts a cow 4 blocks away.
	BlastDamage = 0
	// Speed is the movement speed it has once its charge-up ends, over the one of its entity file.
	Speed = 0.6
	// EasyHealth is the share of its health it has on easy.
	EasyHealth = 0.5
	// NormalHealth is the share of its health it has on normal.
	NormalHealth = 0.75
	// FollowRange is how far its targets may get. Its entity file has none, and the default would
	// drop most targets its goal picks.
	FollowRange = 70
	// Range is how far it can get at a target, and how far its side heads look to the sides.
	Range = 30
	// BarRange is how far its boss bar is seen from, its hud_range.
	BarRange = 55
	// Lonely is how far players have to be for it to heal.
	Lonely = 50
	// Skeletons is how many wither skeletons land with it, but on easy.
	Skeletons = 3
	// ChargeDamage is what its charge deals.
	ChargeDamage = 15
	// HurtBreak is how far past its box it breaks blocks a while after a hurt.
	HurtBreak = 1
	// ChargeBreak is how far past its box it breaks blocks while it charges.
	ChargeBreak = 2
	// Push is the strength, lift and lift cap of the push a wither that charges up gives a
	// player who hits it.
	Push = 0.4
	// PushKeeps is how much of its own speed that player keeps.
	PushKeeps = 0.5

	// rangeUp is how far its side heads look up and down.
	rangeUp = 8
	// stunTicks is how long it holds still after it lands or a black skull hits it.
	stunTicks = 80
	// shotTicks is the time between the middle head's shots at first.
	shotTicks = 20
	// volley is how many shots the middle head's volley has; the last is blue.
	volley = 4
	// volleyReach is the time from the end of a volley to its dash or charge, volleyRest the pause
	// every second armoured volley ends in instead.
	volleyReach, volleyRest = 40, 60
	// armouredWait is how many times longer that time is once it is armoured.
	armouredWait = 2
	// chargeTicks is how long a charge lasts, windupTicks how long it winds up for one.
	chargeTicks, windupTicks = 10, 20
	// breakTicks is the time from a hurt to the blocks around it breaking.
	breakTicks = 20
	// healEvery is how many ticks pass between two healings while it is lonely.
	healEvery = 20
	// idleLooks is how many looks without a target a side head takes before the blue skull, hurtLooks
	// how many such looks a hurt counts for.
	idleLooks, hurtLooks = 15, 3
	// healthSteps is how many parts of its health speed its shots up as they are lost.
	healthSteps = 6
	// fillShare is the share of its health each tick of the charge-up fills.
	fillShare = 0.005
	// spinFirst is how far it turned before the first tick of the charge-up, in degrees, spinMore how
	// much further each tick.
	spinFirst, spinMore = 10, 0.2
	// flickFirst is the pace its armour flickers at first as it dies, in ticks.
	flickFirst = 15
)

// The ticks between a side head's turns: LookTicks after a look and ShotTicks after a shot, each with a
// random part below its spread.
const (
	// LookSpread is the random part of the wait after a look.
	LookSpread = 10
	// ShotSpread is the random part of the wait after a shot.
	ShotSpread = 20

	lookTicks     = 10
	sideShotTicks = 40
)

// Armor is the wither's own armour points: every hit that armour stops is cut by them, in both
// halves of the fight, as measured on BDS 1.26.70 (320 leaves 309.76, 5 leaves 4.7).
const Armor = 4

// The wither's save tags, BDS's.
const (
	// TagSpawn is the charge-up left.
	TagSpawn = "SpawningFrames"
	// TagAerial says it is in its flying half.
	TagAerial = "AirAttack"

	tagInvulnerable = "Invul"
	tagPhases       = "Phase"
	tagMark         = "lastHealthInterval"
	tagInterval     = "firerate"
	tagDying        = "dyingFrames"
)

// Boss is a wither's own state.
type Boss struct {
	// sent is the actor data last shown ([Boss.ShownChanged]).
	sent [5]int64
	// hold is where it stays while it charges up, is stunned or dies.
	hold *behavior.Vec3
	// Spawn is the charge-up left and Dying the death left, in ticks.
	Spawn, Dying int32
	// Cooldown is the pause after a charge or dash.
	Cooldown int32
	// Age counts its ticks from 1, for when its boss bar is offered.
	Age int32
	// Aerial is its first half: flying above its target.
	Aerial bool
	// Landing is set from the moment it turns armoured until it lands.
	Landing bool
	// Charging is set while it runs a charge.
	Charging bool
	// Heads are its side heads' targets.
	Heads [2]behavior.ID

	// stun holds it still, flick is the pace its armour flickers at as it dies and spin how far it
	// turns each tick as it charges up.
	stun, flick int32
	spin        float32
	// interval is the time between the middle head's shots and shot the time to the next.
	interval, shot int32
	// shots counts the middle head's shots since its last blue skull, rests picks every second
	// armoured volley.
	shots int
	rests bool
	// next is the tick each side head acts again, idle its looks without a target.
	next [2]int64
	idle [2]int32
	// breaking counts down to the blocks around it breaking.
	breaking int32
	// reach, counting to 0, starts a dash or a charge at a target it cannot get at; wait is what it
	// counts from at the end of a volley.
	reach, wait int32
	// windup counts down to a charge, charge is the charge left and dir where it goes.
	windup, charge int32
	dir            behavior.Vec3
	// phases is how often it can still turn armoured; half is the health it does at, step the
	// health lost that speeds its shots up and mark the health that was last at.
	phases           int32
	half, step, mark float32
}

// New is a wither of the maximum health past its charge-up, in its flying half.
func New(most float32) Boss {
	return Boss{
		interval: shotTicks, shot: shotTicks, wait: volleyReach, flick: flickFirst, phases: 1, spin: spinFirst,
		half: float32(int(most) / 2), step: float32(int(most) / healthSteps), mark: most, Aerial: true,
		Heads: [2]behavior.ID{behavior.NoID, behavior.NoID},
	}
}

// Frames is the charge-up a client that gets the wither now is shown. BDS shows all of it when it is
// summoned and none to who joins after it, and never sends a change (recorded on 1.26.70); all of it
// to who joins in the middle is a guess.
func (b *Boss) Frames() int32 {
	if b.Spawn > 0 {
		return SpawnTicks
	}
	return 0
}

// Shown is the actor data that changes: the ticks it cannot be hurt, its heads' targets, the middle
// one's given, and whether it is in its flying half.
func (b *Boss) Shown(target behavior.ID) [5]int64 {
	return [5]int64{int64(max(b.Spawn, b.Dying)), int64(target), int64(b.Heads[0]), int64(b.Heads[1]), int64(nbtnum.Bool(b.Aerial))}
}

// BaseSpeed is its movement speed: none until its charge-up is over (recorded on 1.26.70).
func (b *Boss) BaseSpeed() float32 {
	if b.Spawn > 0 {
		return 0
	}
	return Speed
}

// Flies reports that it steers itself: not charging up, stunned or dying.
func (b *Boss) Flies() bool { return b.Spawn == 0 && b.Dying == 0 && b.stun <= 1 }

// Cool counts down the pause after a charge or dash.
func (b *Boss) Cool() {
	if b.Cooldown > 0 {
		b.Cooldown--
	}
}

// Stun makes it hold still for a while.
func (b *Boss) Stun() { b.stun = stunTicks }

// Stunned counts a tick of its stun and reports whether it still holds still.
func (b *Boss) Stunned() bool {
	if b.stun > 0 {
		b.stun--
	}
	return b.stun > 0
}

// Fill is how much health a tick of the charge-up fills.
func Fill(most float32) float32 { return float32(math.Ceil(float64(most) * fillShare)) }

// ChargedUp counts a tick of the charge-up and reports whether that was its last.
func (b *Boss) ChargedUp() bool {
	b.Spawn--
	return b.Spawn == 0
}

// Die starts its death.
func (b *Boss) Die() {
	b.Dying = DeathTicks
	b.Charging, b.stun, b.windup, b.charge = false, 0, 0, 0
}

// DieTick is a tick of its death: whether it is over, and whether its armour flickers, faster and
// faster.
func (b *Boss) DieTick() (over, flickers bool) {
	if b.Dying--; b.Dying == 0 {
		return true, false
	}
	if b.Dying%b.flick != 0 {
		return false, false
	}
	if b.flick > 1 {
		b.flick--
	}
	return false, true
}

// Hurt is a hurt that landed and left it the health: the blocks around it break a while later, its
// shots speed up with every step of its health lost if quickens is set, and at half health it turns
// armoured, which it reports, and comes down.
func (b *Boss) Hurt(health float32, quickens bool) (armoured bool) {
	if b.breaking <= 0 {
		b.breaking = breakTicks
	}
	if quickens && health < b.mark-b.step {
		b.mark -= b.step
		b.interval = max(b.interval/2, 1)
	}
	if health > b.half || b.phases <= 0 {
		return false
	}
	b.phases--
	b.Aerial, b.Landing, b.interval, b.wait = false, true, shotTicks, b.wait*armouredWait
	return true
}

// Lands ends its fall as an armoured wither and stuns it.
func (b *Boss) Lands() {
	b.Landing = false
	b.Stun()
}

// Reach makes it dash or charge next tick, at a target it cannot get at.
func (b *Boss) Reach() { b.reach = 1 }

// Reaches counts down to its dash or charge and reports the tick it is due.
func (b *Boss) Reaches() bool {
	if b.reach <= 0 {
		return false
	}
	b.reach--
	return b.reach == 0
}

// WindUp starts the wait before a charge.
func (b *Boss) WindUp() { b.windup = windupTicks }

// Aim points its next charge along d, unless that is no way at all.
func (b *Boss) Aim(d behavior.Vec3) {
	const least = 1e-4
	n := float32(math.Sqrt(float64(d.X*d.X + d.Y*d.Y + d.Z*d.Z)))
	if n <= least {
		return
	}
	n = 1 / n
	b.dir = behavior.Vec3{X: d.X * n, Y: d.Y * n, Z: d.Z * n}
}

// WoundUp counts down to its charge, which starts if it still has a target.
func (b *Boss) WoundUp(target bool) {
	if b.windup <= 0 {
		return
	}
	if b.windup--; b.windup == 0 && target {
		b.charge, b.Charging = chargeTicks, true
	}
}

// Breaks counts down to the blocks around it breaking after a hurt and reports the tick they do.
func (b *Boss) Breaks() bool {
	if b.breaking <= 0 {
		return false
	}
	b.breaking--
	return b.breaking == 0
}

// HealsAlone reports a tick it heals in while no player is near.
func (b *Boss) HealsAlone() bool { return b.Age%healEvery == 0 }

// Load reads its state from a save. Without one it is in the half its health says. dying reports one
// saved as it died, whose death goes on from there.
func (b *Boss) Load(saved map[string]any, health float32) (dying bool) {
	num := func(k string) (int32, bool) {
		switch v := saved[k].(type) {
		case int32:
			return v, true
		case uint8:
			return int32(v), true
		}
		return 0, false
	}
	aerial, ok := num(TagAerial)
	if !ok {
		if b.Aerial = health > b.half; !b.Aerial {
			b.phases = 0
		}
		return false
	}
	b.Aerial = aerial != 0
	b.Spawn, _ = num(TagSpawn)
	b.phases, _ = num(tagPhases)
	if v, _ := num(tagMark); v > 0 {
		b.mark = float32(v)
	}
	if v, _ := num(tagInterval); v > 0 {
		b.interval = v
	}
	if v, _ := num(tagDying); v > 0 {
		b.Dying = v
	}
	return b.Dying > 0
}

// Save writes its state to a save.
func (b *Boss) Save(data map[string]any) {
	data[TagSpawn], data[tagInvulnerable] = b.Spawn, b.Spawn
	data[TagAerial], data[tagPhases] = nbtnum.Bool(b.Aerial), b.phases
	data[tagMark], data[tagInterval] = int32(b.mark), b.interval
	data[tagDying] = b.Dying
}

// Dash is the dash the boss asks its goal for.
type Dash struct {
	// Wanted is set while the boss asks for one, Running while the goal runs it.
	Wanted, Running bool
	// delay is what the goal's last dash set the engine's timer to; ended is set until the
	// engine took it.
	delay int32
	ended bool
}

// End ends the dash; delay is the time until the next.
func (d *Dash) End(delay int32) { *d = Dash{delay: delay, ended: true} }

// TakeEnd reports, once, the delay a dash that ended asked for.
func (d *Dash) TakeEnd() (delay int32, ok bool) {
	if !d.ended {
		return 0, false
	}
	d.ended = false
	return d.delay, true
}

// Tally is who hurt it and how much, in the order they first did.
type Tally []behavior.Damager

// Add adds damage by the entity.
func (t *Tally) Add(by behavior.ID, damage int32) {
	if by == behavior.NoID || damage <= 0 {
		return
	}
	for i := range *t {
		if (*t)[i].ID == by {
			(*t)[i].Damage += damage
			return
		}
	}
	*t = append(*t, behavior.Damager{ID: by, Damage: damage})
}

// roseDealers are the entities whose kill leaves a wither rose: the wither and its two skulls.
var roseDealers = map[string]bool{
	entityname.Wither: true, entityname.WitherSkull: true, entityname.WitherSkullDangerous: true,
}

// LeavesRose reports that a kill dealt by the entity named dealer leaves a wither rose.
func LeavesRose(dealer string) bool { return roseDealers[dealer] }

// Hold keeps the wither where it was when the hold began, as BDS skips its movement while it
// charges up, is stunned or dies, and returns where it is at pos and its speed for vel; it still
// falls unless height is set.
func (b *Boss) Hold(pos, vel behavior.Vec3, height bool) (at, speed behavior.Vec3) {
	if b.hold == nil {
		p := pos
		b.hold = &p
	}
	if height {
		return *b.hold, behavior.Vec3{}
	}
	b.hold.Y = pos.Y
	return *b.hold, behavior.Vec3{Y: vel.Y}
}

// Free ends a hold.
func (b *Boss) Free() { b.hold = nil }

// Data adds the wither's actor data, with target its main target.
func (b *Boss) Data(md protocol.EntityMetadata, target behavior.ID) {
	d := b.Shown(target)
	md[protocol.EntityDataKeyInvulnerableTicks] = int32(d[0]) //nolint:gosec // a tick count
	md[protocol.EntityDataKeyTargetA] = d[1]
	md[protocol.EntityDataKeyTargetB] = d[2]
	md[protocol.EntityDataKeyTargetC] = d[3]
	md[protocol.EntityDataKeyAerialAttack] = int16(d[4]) //nolint:gosec // 0 or 1
	// FlagsChanged leaves the key out.
	md[protocol.EntityDataKeySpawningFrames] = b.Frames()
}

// ShownChanged reports that the actor data that changes ([Boss.Shown]) is not what it last was.
func (b *Boss) ShownChanged(target behavior.ID) bool {
	d := b.Shown(target)
	if d == b.sent {
		return false
	}
	b.sent = d
	return true
}

// SpawnHealth is the most health of a wither that appears on difficulty d, out of most, its
// definition's: less on easy and normal.
func SpawnHealth(most float32, d difficulty.Level) float32 {
	switch d {
	case difficulty.Easy:
		return most * EasyHealth
	case difficulty.Normal:
		return most * NormalHealth
	}
	return most
}

// Near reports that at is in box grown by dist every way.
func Near(box behavior.Box, at behavior.Vec3, dist float32) bool {
	return at.X >= box.Min.X-dist && at.X <= box.Max.X+dist && at.Y >= box.Min.Y-dist && at.Y <= box.Max.Y+dist &&
		at.Z >= box.Min.Z-dist && at.Z <= box.Max.Z+dist
}
