package spawner

import (
	"math/rand/v2"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/world/cube"
)

// Trial spawners, as BDS 1.26.70. The block's
// trial_spawner_state runs 0 inactive, 1 waiting for players, 2 active, 3 waiting to eject,
// 4 ejecting, 5 cooldown; its ominous flag picks the ominous config. Each tick:
//
//   - Tracked mobs (only those it spawned) are dropped when gone, dead or more than 47
//     blocks from the block's corner.
//   - States 1 and 2 need spawning allowed (not peaceful, the world's domobspawning rule);
//     without it the run is cleared and the spawner waits in state 1.
//   - Every 20 ticks (offset by the position) in states 1, 2 and 5, players within the
//     spawner's range of its corner are looked for: not creative, alive, not spectating, and
//     only while nobody is registered, seen from the spawner's centre. Bad Omen becomes Trial
//     Omen (18000 ticks per level); a Trial Omen player in range turns the spawner ominous.
//     In states 1 and 2 new players are registered (LevelEvent 3611, 3615 when ominous).
//   - Active: a mob spawns every ticks_between_spawn while fewer than the total were spawned
//     and fewer than the simultaneous count live; the limits grow per registered player.
//     Ominous, an item spawner drops a loot item over a registered player every 160 ticks.
//     All spawned and none left: the cooldown starts and the spawner waits to eject.
//   - 40 ticks later a reward table is picked; every 30 ticks after one roll of it is thrown
//     out per registered player, then the cooldown runs out and the spawner waits again.
//
// Sight lines are a ray of camera shapes from the player's eyes (or the spawn spot) to the
// spawner's centre whose first block hit must be the spawner; glass, panes, iron bars and thin
// blocks (carpets, redstone wire, rails, snow layers) let it through.

// Trial spawner values (BDS 1.26.70).
const (
	// RequiredRange is the default range, in blocks, players are found in.
	RequiredRange = 14
	// TrackRange is how far, in blocks, a tracked mob may wander before it is forgotten.
	TrackRange = 47
	// firstSpawnDelay is the least wait, in ticks, from a registration to a spawn.
	firstSpawnDelay = 40
	// omenTicks is the Trial Omen's duration per Bad Omen level.
	omenTicks = 18000
	// itemInterval is the ticks between an ominous run's item drops.
	itemInterval = 160
	// SightRange is how far a spawn spot may be seen from the spawner.
	SightRange = 200
	// spawnRise is how many heights a mob may spawn at: the spawner's own, one below and one above.
	spawnRise = 3
)

// State is what a trial spawner is doing (its trial_spawner_state).
type State = int32

// The states of a trial spawner.
const (
	// Inactive is a spawner that has no mob to spawn.
	Inactive State = iota
	// Waiting is one that waits for players.
	Waiting
	// Active is one in the middle of a run.
	Active
	// WaitingEject is one whose run is over and whose reward is not picked yet.
	WaitingEject
	// Ejecting is one that throws its rewards out.
	Ejecting
	// Cooling is one that rests until it waits for players again.
	Cooling
)

// Trial is the state and the rules of one trial spawner: its configs, its run and its cooldown. Runs:
// owner of its block.
type Trial struct {
	// requiredRange is how far, in blocks, players are found (saved per spawner).
	requiredRange int32
	// registered are the unique IDs of the players taking part in the run, in order.
	registered []int64
	// tracked are the unique IDs of the mobs it spawned that still count.
	tracked []int64
	// totalSpawned counts the run's spawns (not kills).
	totalSpawned int32
	// nextSpawn is the game tick the next mob may spawn at.
	nextSpawn int64
	// cooldownEnd is the game tick the cooldown ends at, 0 for none.
	cooldownEnd int64
	// selectedLoot is the reward table picked for this run, "" for none.
	selectedLoot string
	// next is the mob it spawns next (and shows spinning inside), nil for none.
	next *Mob
	// normal and ominous are its two configs.
	normal, ominous Config
	// saved is the data it was loaded with, written back for the fields not run here.
	saved map[string]any
}

// Config is the config the spawner runs now.
func (t *Trial) Config(ominous bool) *Config {
	if ominous {
		return &t.ominous
	}
	return &t.normal
}

// Range is how far, in blocks, players are found.
func (t *Trial) Range() int32 { return t.requiredRange }

// Next is the mob it spawns next, nil for none.
func (t *Trial) Next() *Mob { return t.next }

// Reward is the reward table picked for this run, "" for none.
func (t *Trial) Reward() string { return t.selectedLoot }

// Players are the unique IDs of the players in the run, in the order they came. Read-only.
func (t *Trial) Players() []int64 { return t.registered }

// Mobs are the unique IDs of the mobs it spawned that still count. Read-only.
func (t *Trial) Mobs() []int64 { return t.tracked }

// SetMob makes typ the only mob of both configs, which keep the rest, and forgets the run, the
// reward and the cooldown.
func (t *Trial) SetMob(typ string) {
	for _, c := range []*Config{&t.normal, &t.ominous} {
		// The config is the spawner's own now, no longer the one it was named by.
		c.Name, c.Mobs = "", []Mob{{Type: typ, Weight: MobWeight}}
	}
	t.Clear()
	t.cooldownEnd, t.selectedLoot, t.next = 0, "", nil
}

// Clear forgets the run: counters, players, tracked mobs and the next spawn time. True
// when there was anything to forget.
func (t *Trial) Clear() bool {
	changed := t.totalSpawned != 0 || t.nextSpawn != 0 || len(t.registered) != 0 || len(t.tracked) != 0
	t.totalSpawned, t.nextSpawn = 0, 0
	t.registered, t.tracked = t.registered[:0], t.tracked[:0]
	return changed
}

// KeepMobs forgets the mobs that no longer count. True when there were any.
func (t *Trial) KeepMobs(counts func(id int64) bool) bool {
	kept := t.tracked[:0]
	for _, id := range t.tracked {
		if counts(id) {
			kept = append(kept, id)
		}
	}
	gone := len(kept) != len(t.tracked)
	t.tracked = kept
	return gone
}

// Registered reports a player in the run.
func (t *Trial) Registered(id int64) bool { return slices.Contains(t.registered, id) }

// Tracked reports a mob of the run.
func (t *Trial) Tracked(id int64) bool { return slices.Contains(t.tracked, id) }

// Register takes players into the run. True when there were any; the next mob comes 40 ticks later
// at the earliest.
func (t *Trial) Register(now int64, players ...int64) bool {
	if len(players) == 0 {
		return false
	}
	t.registered = append(t.registered, players...)
	t.nextSpawn = max(t.nextSpawn, now+firstSpawnDelay)
	return true
}

// OmenTicks is how long the Trial Omen lasts that a Bad Omen of this amplifier becomes.
func OmenTicks(amplifier int32) int32 { return omenTicks * (amplifier + 1) }

// TurnOminous starts the run again on the ominous config, without a next mob.
func (t *Trial) TurnOminous(now int64) {
	t.next, t.totalSpawned, t.tracked = nil, 0, t.tracked[:0]
	t.nextSpawn = now + int64(t.ominous.TicksBetween)
}

// Start begins a run when players are registered.
func (t *Trial) Start() bool {
	if len(t.registered) == 0 {
		return false
	}
	t.totalSpawned = 0
	return true
}

// Finished reports a run with every mob spawned and none left; its cooldown starts then.
func (t *Trial) Finished(now int64, cfg *Config) bool {
	total, _ := cfg.Limits(len(t.registered))
	if t.totalSpawned < total || len(t.tracked) > 0 {
		return false
	}
	t.cooldownEnd = now + int64(cfg.Cooldown)
	return true
}

// ItemDue reports a tick an ominous run drops an item.
func ItemDue(now int64) bool { return now%itemInterval == 0 }

// SpawnDue reports a tick the run may spawn a mob: fewer than its total were spawned, fewer than its
// simultaneous count live, and it is time.
func (t *Trial) SpawnDue(now int64, cfg *Config) bool {
	total, simultaneous := cfg.Limits(len(t.registered))
	return t.totalSpawned < total && int32(len(t.tracked)) < simultaneous && now >= t.nextSpawn //nolint:gosec // a handful of mobs
}

// Spot is a random spot a spawner at pos tries to spawn a mob at.
func (c *Config) Spot(pos cube.Pos) mgl32.Vec3 {
	reach := float32(c.SpawnRange)
	return mgl32.Vec3{
		float32(pos[0]) + reach*(rand.Float32()-rand.Float32()) + 0.5, //nolint:gosec // gameplay randomness
		float32(pos[1] + rand.IntN(spawnRise) - 1),                    //nolint:gosec // gameplay randomness
		float32(pos[2]) + reach*(rand.Float32()-rand.Float32()) + 0.5, //nolint:gosec // gameplay randomness
	}
}

// InRange reports a block near enough to a spawner at pos to spawn in, counted along the axes.
func (c *Config) InRange(pos, block cube.Pos) bool {
	d := 0
	for i := range pos {
		d += max(block[i]-pos[i], pos[i]-block[i])
	}
	return d <= int(c.SpawnRange)
}

// Spawned counts a mob the run spawned.
func (t *Trial) Spawned(id, now int64, cfg *Config) {
	t.tracked = append(t.tracked, id)
	t.totalSpawned++
	t.nextSpawn = now + int64(cfg.TicksBetween)
}

// Roll picks the next mob by weight from cfg. True when it is another than before; mobs that all weigh
// nothing change nothing.
func (t *Trial) Roll(cfg *Config) bool {
	i := PickWeight(len(cfg.Mobs), func(i int) int32 { return cfg.Mobs[i].Weight })
	if i < 0 || t.next == &cfg.Mobs[i] {
		return false
	}
	t.next = &cfg.Mobs[i]
	return true
}

// PickReward picks the reward table of a finished run once it is time, which it reports.
func (t *Trial) PickReward(now int64, cfg *Config) bool {
	if !PickDue(now, t.cooldownEnd, cfg.Cooldown) {
		return false
	}
	t.selectedLoot = PickTable(cfg.Eject)
	return true
}

// RewardDue reports a tick a reward is thrown on.
func (t *Trial) RewardDue(now int64, cfg *Config) bool {
	return EjectDue(now, t.cooldownEnd, cfg.Cooldown)
}

// Paid takes the last registered player, who got a reward, out of the run.
func (t *Trial) Paid() { t.registered = t.registered[:len(t.registered)-1] }

// Rested ends the cooldown and forgets the run once it is time, which it reports.
func (t *Trial) Rested(now int64) bool {
	if now < t.cooldownEnd {
		return false
	}
	t.Clear()
	t.cooldownEnd, t.next = 0, nil
	return true
}
