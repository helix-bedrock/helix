package vault

import (
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/world/cube"
	wgrand "github.com/helix-bedrock/worldgen/rand"
)

// Vaults, as BDS. The block's vault_state runs
// inactive, active, unlocking, ejecting; its ominous flag only picks the look and, through
// the trial chamber template, the key and loot table. Each tick:
//
//   - On game ticks divisible by 20 while active the shown item is re-rolled: one roll of
//     the display table (or the loot table) with the level random, no luck and no player,
//     one of its stacks picked at random.
//   - Nothing more happens before the saved resume tick. Inactive and active look for
//     players (not spectating, not yet rewarded, creative counts) within 4 (inactive) or
//     4.5 (active) blocks of the centre every 20 ticks: any found makes it active.
//   - A player using the right key on an active vault rolls the loot table with their luck
//     and a random seeded from the world seed, the block and the player, so the same player
//     always gets the same roll. A non-empty roll takes the key (not in creative), unlocks
//     for 14 ticks, then one item is thrown out every 20 ticks, last first; 20 ticks after
//     the last it looks for players again. Thrown items can be picked up at once.
//   - A wrong key or too few keys plays the fail sound, an already rewarded player the
//     reject sound; either plays only 15 ticks past the stored time, which is then set 15
//     ticks ahead, so once per 30 ticks. Up to 128 rewarded players are kept, the oldest
//     dropped.

// Vault values (BDS).
const (
	// activationRange is the default range, in blocks from the centre, that turns an
	// inactive vault active.
	activationRange = 4.0
	// deactivationRange is the default range, in blocks from the centre, an active vault
	// keeps players connected in.
	deactivationRange = 4.5
	// checkInterval is the ticks between two state updates (player checks, ejections).
	checkInterval = 20
	// UnlockTicks is the ticks from a key going in to the vault starting to eject.
	UnlockTicks = 14
	// displayInterval is the ticks between two shown items while active.
	displayInterval = 20
	// rejectDelay is how far ahead a reject sound stores its time, and how far past
	// that time the next one may play.
	rejectDelay = 15
	// MaxRewarded is how many rewarded players a vault keeps; the oldest goes first.
	MaxRewarded = 128
	// defaultLoot is the loot table a vault starts with.
	defaultLoot = "loot_tables/chests/trial_chambers/reward.json"
	// EjectUp is the height above the block's bottom items are thrown out at.
	EjectUp = 1.075
	// EjectSoundUp is the height above the block's bottom the eject sound plays at.
	EjectSoundUp = 1.2
	// ejectSpread scales the difference of two random numbers into a thrown item's
	// speed along each axis.
	ejectSpread = 0.034455
	// ejectLift is the upward speed added to a thrown item.
	ejectLift = 0.2
	// lootSalt is the text mixed into the seed of a key's loot roll.
	lootSalt = "minecraft:vault_loot"
	// ProgressScale turns the ejection progress (0 to 1) into the eject sound's data.
	ProgressScale = 1000
)

// State is what a vault is doing (its vault_state, saved as a string on the block).
type State int32

// The states of a vault.
const (
	// Inactive is a vault with no player near.
	Inactive State = iota
	// Active is one that shows its items to the players near and takes keys.
	Active
	// Unlocking is one a key just went into.
	Unlocking
	// Ejecting is one that throws its reward out.
	Ejecting
)

// Value is the state's vault_state value.
func (s State) Value() string {
	switch s {
	case Active:
		return statename.ValueActive
	case Unlocking:
		return statename.ValueUnlocking
	case Ejecting:
		return statename.ValueEjecting
	}
	return statename.ValueInactive
}

// StateOf is the state of a vault_state value, Inactive for one there is none of.
func StateOf(value string) State {
	for s := Inactive; s <= Ejecting; s++ {
		if s.Value() == value {
			return s
		}
	}
	return Inactive
}

// Act is what a vault does on a tick its state is updated.
type Act uint8

// The acts of a vault.
const (
	// Look has it look for players within [Vault.Reach]: any makes it active, none inactive.
	Look Act = iota
	// OpenShutter has it start to throw its reward out.
	OpenShutter
	// Throw has it throw out one item.
	Throw
)

// Vault is the state and the rules of one vault. Runs: owner of its block.
type Vault struct {
	// key is the item (name, aux and least count) that opens the vault.
	key item.Stack
	// lootTable is the reward table, a Bedrock path; "" for none.
	lootTable string
	// displayLoot is the table the shown item is rolled from, a Bedrock path; "" uses
	// lootTable.
	displayLoot string
	// activation is the range, in blocks from the centre, that turns it active.
	activation float32
	// deactivation is the range, in blocks from the centre, that keeps it active.
	deactivation float32
	// display is the item shown spinning inside; empty for none.
	display item.Stack
	// connected are the unique IDs of the players in range, sent to clients for particles.
	connected []int64
	// resumeAt is the game tick the state updates resume at.
	resumeAt int64
	// toEject are the items still to throw out; the last goes first.
	toEject []item.Stack
	// rewarded are the unique IDs of players who opened it, oldest first, at most 128.
	rewarded []int64
	// totalEject is how many items the open roll gave, for the eject sound's progress.
	totalEject int64
	// rejectAt is the stored reject time: the tick of the last reject sound plus 15. Not
	// saved, as in BDS.
	rejectAt int64
	// saved is the data it was loaded with, written back for the fields not run here.
	saved map[string]any
}

// New is a vault with BDS's defaults: a trial key and the trial chamber reward table.
func New() Vault {
	return Vault{
		key:          item.Stack{Name: itemname.TrialKey, Count: 1},
		lootTable:    defaultLoot,
		activation:   activationRange,
		deactivation: deactivationRange,
		rejectAt:     -2 * rejectDelay,
	}
}

// Configured reports a key and a loot table set, which opening and the display need.
func (v *Vault) Configured() bool { return !v.key.Empty() && v.lootTable != "" }

// Key is the item that opens the vault, with the least count of it.
func (v *Vault) Key() item.Stack { return v.key }

// LootTable is the reward table, a Bedrock path; "" for none.
func (v *Vault) LootTable() string { return v.lootTable }

// DisplayTable is the table the shown item is rolled from: the display table, or the reward
// table when none is set.
func (v *Vault) DisplayTable() string {
	if v.displayLoot == "" {
		return v.lootTable
	}
	return v.displayLoot
}

// DisplayDue reports a tick a vault in this state shows another item.
func DisplayDue(state State, now int64) bool { return state == Active && now%displayInterval == 0 }

// Due reports a tick the vault's state is updated on.
func (v *Vault) Due(now int64) bool { return now >= v.resumeAt }

// Update is what a vault in this state does on a tick it is [Vault.Due], and the update after
// it is 20 ticks later.
func (v *Vault) Update(state State, now int64) Act {
	v.resumeAt = now + checkInterval
	switch {
	case state == Unlocking:
		return OpenShutter
	case state != Ejecting:
		return Look
	case len(v.toEject) > 0:
		return Throw
	}
	v.totalEject = 0
	return Look
}

// Reach is how far from its centre, in blocks, a vault in this state looks for players.
func (v *Vault) Reach(state State) float32 {
	if state == Inactive {
		return v.activation
	}
	return v.deactivation
}

// Connect takes the players found in reach, which it sorts, and gives the state they make: active with
// any, else inactive. Changed is true when they are not the ones found before.
func (v *Vault) Connect(found []int64) (state State, changed bool) {
	slices.Sort(found)
	if changed = !slices.Equal(found, v.connected); changed {
		v.connected = append(v.connected[:0], found...)
	}
	if len(found) > 0 {
		return Active, changed
	}
	return Inactive, changed
}

// Rewarded reports a player who already opened the vault.
func (v *Vault) Rewarded(id int64) bool { return slices.Contains(v.rewarded, id) }

// reward records a player who opened the vault, dropping the oldest past 128.
func (v *Vault) reward(id int64) {
	v.rewarded = append(v.rewarded, id)
	if over := len(v.rewarded) - MaxRewarded; over > 0 {
		v.rewarded = append(v.rewarded[:0], v.rewarded[over:]...)
	}
}

// Display is the item shown inside, empty for none.
func (v *Vault) Display() item.Stack { return v.display }

// SetDisplay sets the shown item. True when it is another than before.
func (v *Vault) SetDisplay(it item.Stack) bool {
	if it.Empty() && v.display.Empty() || it.StacksWith(v.display) && it.Count == v.display.Count {
		return false
	}
	v.display = it
	return true
}

// Eject takes the last item to throw out, and gives the one shown after it (empty for none) and the
// progress, from the count before the take: 1 - (left - 1) / (total - 1), so 0 for the first item and
// 1 for the last (1 when the roll gave one item).
func (v *Vault) Eject() (it, next item.Stack, progress float32) {
	n := len(v.toEject)
	if n == 0 {
		return item.Stack{}, item.Stack{}, 1
	}
	it = v.toEject[n-1]
	v.toEject = v.toEject[:n-1]
	if n > 1 {
		next = v.toEject[n-2]
	}
	progress = 1
	if v.totalEject > 1 {
		progress = 1 - float32(n-1)/float32(v.totalEject-1)
	}
	return it, next, progress
}

// EjectVelocity is a thrown item's velocity.
func EjectVelocity(rnd loot.Random) mgl32.Vec3 {
	// BDS draws a speed first and multiplies it away on every axis; the draw is kept so the
	// spread draws that follow come from the same point in the random stream.
	_ = rnd.Float()
	return mgl32.Vec3{
		(rnd.Float() - rnd.Float()) * ejectSpread,
		(rnd.Float()-rnd.Float())*ejectSpread + ejectLift,
		(rnd.Float() - rnd.Float()) * ejectSpread,
	}
}

// LootSeed is the seed of a key's loot roll, as BDS builds it: a Xoroshiro128++ from the
// world seed forks a factory, the MD5 of "minecraft:vault_loot" picks a generator from it, its
// next two outputs XORed with the player's unique ID seed a second generator, that one forks a
// second factory, the block position picks a generator from that, and the low 32 bits of its
// first output are the Mersenne Twister seed. One player always gets the same roll from one
// vault.
func LootSeed(worldSeed int64, pos cube.Pos, player int64) uint32 {
	world := wgrand.NewXoroshiro(wgrand.Seed128(worldSeed))
	named := world.Fork().FromHash(lootSalt)
	id := uint64(player) //nolint:gosec // the ID's bits
	perPlayer := wgrand.NewXoroshiro(named.Uint64()^id, named.Uint64()^id)
	at := perPlayer.Fork().At(int32(pos[0]), int32(pos[1]), int32(pos[2])) //nolint:gosec // block coordinates fit
	return uint32(at.Uint64())                                             //nolint:gosec // truncated to the MT seed size
}

// KeyFits reports held as the vault's key: the same item and aux, at least the key's count.
func (v *Vault) KeyFits(held item.Stack) bool {
	return !held.Empty() && held.Name == v.key.Name && held.Meta == v.key.Meta && held.Count >= v.key.Count
}

// Open starts the unlocking for a player whose key fitted, with roll as the reward: false
// (nothing changes) for an empty roll.
func (v *Vault) Open(id, now int64, roll []item.Stack) bool {
	if len(roll) == 0 {
		return false
	}
	v.toEject = roll
	v.totalEject = int64(len(roll))
	v.display = roll[len(roll)-1]
	v.resumeAt = now + UnlockTicks
	v.reward(id)
	return true
}

// RejectAllowed reports a reject sound may play at now: 15 ticks past the stored time,
// which it then sets to now + 15.
func (v *Vault) RejectAllowed(now int64) bool {
	if now < v.rejectAt+rejectDelay {
		return false
	}
	v.rejectAt = now + rejectDelay
	return true
}
