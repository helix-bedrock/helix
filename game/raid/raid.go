// Package raid holds what a village's raid is, apart from the village and the world: its
// states and their times, the waves and the mobs in them, how full its bar is, and its save
// format. The village that is raided keeps the Raid, ticks it and does what each tick asks
// for (package village); nothing of a raid is kept with players or mobs.
//
// API: advanced (may change with Minecraft versions).
package raid

import "slices"

// State is what a raid is doing. The numbers are those saved in the world.
type State int32

// The states, in the order a raid runs through them. Prepare to Fight repeat for each wave.
const (
	// Prepare fills the bar before a wave.
	Prepare State = iota
	// Place looks for where the wave comes in, once a tick.
	Place
	// Spawn puts the wave there.
	Spawn
	// Fight lasts until every raider of the wave is gone, or the village is lost.
	Fight
	// Reward is the tick after the last wave.
	Reward
	// Over shows how the raid ended.
	Over
	// Finished is a raid its village drops.
	Finished
)

// Status is how a raid went. The numbers are those saved in the world.
type Status int32

// The statuses.
const (
	// Ongoing is a raid not decided yet.
	Ongoing Status = iota
	// Won is a raid whose last wave was beaten.
	Won
	// Lost is a raid that left the village without beds or without villagers.
	Lost
)

// Vanilla's times, in ticks, and limits.
const (
	// PrepareTicks is how long the bar fills before each wave.
	PrepareTicks = 300
	// clearedDelay is the wait between the last raider of a wave and the next wave.
	clearedDelay = 40
	// helpDelay is how long no raider may fall before the horn tells where one is.
	helpDelay = 600
	// overTicks is how long the bar shows how the raid ended.
	overTicks = 600
	// fightLimit is how long one wave may last before the raid gives up.
	fightLimit = 48000
	// spawnFailures is how many waves in a row may fail to spawn before the raid gives up.
	spawnFailures = 5
	// Attempts is how many ways of looking for a place there are; a raid that finds none
	// in as many ticks gives up.
	Attempts = 6
	// Margin is how far, in blocks, the raided area reaches past the village on each side.
	Margin = 32
	// PlayerRange is how near, in blocks, a player must be to where a wave comes in.
	PlayerRange = 128
	// HeroTicks is how long Hero of the Village lasts: 40 minutes.
	HeroTicks = 48000
)

// wavesOf is how many waves a raid has by the world's difficulty, peaceful first.
var wavesOf = [...]uint8{0, 3, 5, 7}

// Waves is how many waves a raid begun on the difficulty has, 0 for none.
func Waves(difficulty int32) uint8 {
	if difficulty < 0 || int(difficulty) >= len(wavesOf) {
		return 0
	}
	return wavesOf[difficulty]
}

// Pos is a point in the world.
type Pos struct{ X, Y, Z float32 }

// Raid is one village's raid. It is not safe for use by several goroutines at once: the
// village's manager guards it with its lock.
type Raid struct {
	state  State
	status Status
	// wave is the wave under way, counted from 0, and waves how many there are.
	wave, waves uint8
	// gameTick is the latest world tick the raid ran on, -1 before its first.
	gameTick int64
	// ticks is how long the raid has been in its state.
	ticks int64
	// cleared and help count down clearedDelay and helpDelay. They start over on a load.
	cleared, help int32
	// place is where the wave comes in.
	place Pos
	// raiders are the unique IDs of the wave's mobs still fighting, in the order they came.
	raiders []int64
	// spawned is how many mobs the wave had, and maxHealth their health when they came.
	spawned   uint8
	maxHealth float32
	// failures is how often this wave failed to spawn.
	failures uint8
	// heroes are the unique IDs of the players who killed a raider. BDS does not save them.
	heroes []int64
}

// New begins a raid on the difficulty; nil on peaceful, which has none.
func New(difficulty int32) *Raid {
	n := Waves(difficulty)
	if n == 0 {
		return nil
	}
	return &Raid{waves: n, gameTick: -1, cleared: clearedDelay, help: helpDelay}
}

// State is what the raid is doing.
func (r *Raid) State() State { return r.state }

// Status is how the raid went.
func (r *Raid) Status() Status { return r.status }

// Wave is the wave under way, counted from 0.
func (r *Raid) Wave() uint8 { return r.wave }

// Waves is how many waves the raid has.
func (r *Raid) Waves() uint8 { return r.waves }

// Place is where the wave comes in.
func (r *Raid) Place() Pos { return r.place }

// Raiders are the unique IDs of the raiders still fighting. The caller must not change them.
func (r *Raid) Raiders() []int64 { return r.raiders }

// Heroes are the unique IDs of the players who killed a raider. The caller must not change
// them.
func (r *Raid) Heroes() []int64 { return r.heroes }

// Fighting reports whether id is a raider of the wave under way.
func (r *Raid) Fighting(id int64) bool { return slices.Contains(r.raiders, id) }

// AddHero counts a player who killed a raider to those the village thanks.
func (r *Raid) AddHero(id int64) {
	if !slices.Contains(r.heroes, id) {
		r.heroes = append(r.heroes, id)
	}
}

// Join adds a mob that came after its wave (a rider) with the health it has.
func (r *Raid) Join(id int64, health float32) {
	if r.Fighting(id) {
		return
	}
	r.raiders = append(r.raiders, id)
	r.spawned++
	r.maxHealth += health
}

// Action is what a tick asks the village to do.
type Action uint8

// The actions.
const (
	// None asks for nothing.
	None Action = iota
	// FindPlace asks for a place by way Attempt, answered with Placed.
	FindPlace
	// SpawnWave asks for the wave's mobs at Place, answered with Spawned.
	SpawnWave
	// SoundHelp asks for the horn at one of the raiders.
	SoundHelp
	// Win asks for the heroes' reward and the villagers' joy.
	Win
	// Lose asks for the raiders' joy.
	Lose
	// Expire asks to let the raiders despawn and to drop the raid.
	Expire
	// Drop asks to drop the raid.
	Drop
)

// Tick runs the raid for one tick. here reports whether a raider still belongs to the
// village, and lost whether the village has no bed or no villager left; both are asked for
// only during a fight. gone is called for each raider that no longer belongs.
func (r *Raid) Tick(now int64, here func(id int64) bool, lost func() bool, gone func(id int64)) Action {
	if r.state == Finished {
		return Drop
	}
	if r.state == Fight && r.ticks > fightLimit {
		return Expire
	}
	r.gameTick = max(r.gameTick, now)
	r.ticks++
	switch r.state {
	case Prepare:
		if r.ticks >= PrepareTicks {
			r.enter(Place)
		}
	case Place:
		return FindPlace
	case Spawn:
		return SpawnWave
	case Fight:
		return r.fight(here, lost, gone)
	case Reward:
		r.status = Won
		r.enter(Over)
		return Win
	case Over:
		if r.ticks >= overTicks {
			r.enter(Finished)
		}
	}
	return None
}

// enter begins a state with its times started over.
func (r *Raid) enter(s State) {
	r.state, r.ticks = s, 0
	r.cleared, r.help = clearedDelay, helpDelay
}

// fight is a tick of a wave: who left, the horn while none does, the next wave once all
// have, and last whether the village is lost.
func (r *Raid) fight(here func(id int64) bool, lost func() bool, gone func(id int64)) Action {
	r.raiders = slices.DeleteFunc(r.raiders, func(id int64) bool {
		if here(id) {
			return false
		}
		gone(id)
		r.help = helpDelay
		return true
	})
	act := None
	if len(r.raiders) > 0 {
		if r.help--; r.help <= 0 {
			r.help = helpDelay
			act = SoundHelp
		}
	} else if r.cleared--; r.cleared < 0 {
		r.wave++
		if r.wave >= r.waves {
			r.enter(Reward)
		} else {
			r.enter(Prepare)
		}
	}
	if lost() {
		r.status = Lost
		r.enter(Over)
		return Lose
	}
	return act
}

// Attempt is the way of looking for a place this tick asks for, 0 to Attempts-1.
func (r *Raid) Attempt() int { return int(r.ticks - 1) }

// Placed answers FindPlace: the wave comes in at p, or nowhere yet. It reports whether the
// raid goes on; one that ran out of ways is finished.
func (r *Raid) Placed(p Pos, ok bool) bool {
	switch {
	case ok:
		r.place = p
		r.enter(Spawn)
	case r.Attempt() >= Attempts:
		r.enter(Finished)
		return false
	}
	return true
}

// Spawned answers SpawnWave with the wave's mobs and the health they have together. None
// looks for another place, or gives the raid up after too many failures.
func (r *Raid) Spawned(ids []int64, health float32) {
	if len(ids) == 0 {
		r.failures++
		if r.failures > spawnFailures {
			r.enter(Finished)
		} else {
			r.enter(Place)
		}
		return
	}
	r.raiders = append(r.raiders[:0], ids...)
	r.spawned = uint8(min(len(ids), 255)) //nolint:gosec // bounded
	r.maxHealth, r.failures = health, 0
	r.enter(Fight)
}

// Bar is how full the raid's bar is, 0 to 1: filling before a wave, then the raiders' health
// left, which is only asked for from the fight on.
func (r *Raid) Bar(health func() float32) float32 {
	switch r.state {
	case Prepare:
		return min(float32(r.ticks)/PrepareTicks, 1)
	case Place, Spawn:
		return 1
	}
	if r.maxHealth <= 0 {
		return 0
	}
	return min(max(health()/r.maxHealth, 0), 1)
}
