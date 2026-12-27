// Package trader is the schedule of the wandering trader: when one is due, where it is put and
// which one is out, as BDS 1.26.70 keeps them. Times, chances and places were read and compared
// with traders BDS spawned; the engine finds the places' ground and makes the mob.
//
// API: internal (the world's own schedule; plugins refuse a trader with MobSpawnEvent)
package trader

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/game/daytime"
	"github.com/helix-bedrock/protocol/nbt"
)

// The rules of BDS, which no data file has.
const (
	// checkEvery is how many game ticks lie between two rolls for a trader.
	checkEvery = daytime.DayLength
	// VillageMargin is how far outside a village a player still brings the trader to its bell.
	VillageMargin = 24
	// bellReach is how many blocks from the bell the trader comes at most, from 1.
	bellReach = 2
	// wildChance is the chance, each tick a trader is due but got no place at a bell, that places
	// around the player are tried: wildTries of them, wildReach blocks away.
	wildChance = 0.0001
	wildTries  = 10
	wildReach  = 24
	// KeepRange is how near a player keeps a trader that is out from being replaced.
	KeepRange = 24
)

// chances are the chances of a roll by the days since the last trader; the last one stays.
var chances = [...]float32{0, 0.25, 0.5, 0.75}

// NoTrader is the ID of no trader: no entity has it.
const NoTrader = 0

// Random is the random numbers the schedule draws.
type Random interface {
	// Float32 is a number in [0, 1).
	Float32() float32
	// IntN is a number in [0, n).
	IntN(n int) int
}

// Schedule is when the next trader comes and which one is out. One goroutine uses it at a time.
type Schedule struct {
	// next is the game tick of the next roll, and days the rolls missed since the last trader.
	next int64
	days int32
	// due is set from a roll that hit until the trader found a place.
	due bool
	// out is the unique ID of the trader that came last, NoTrader for none.
	out int64
}

// saved is the schedule as BDS saves it. ID is left out with no trader.
type saved struct {
	Next int64 `nbt:"nextWTSpawnCheckTick"`
	Due  bool  `nbt:"isSpawningWT"`
	Days int32 `nbt:"daysSinceLastWTSpawn"`
	ID   int64 `nbt:"existingWT,omitempty"`
}

// New is the schedule of a new world: its first roll is at once, and never hits.
func New() *Schedule { return &Schedule{} }

// Load reads a schedule as BDS saves it. With an error the schedule is a new world's.
func Load(value []byte) (*Schedule, error) {
	s := New()
	var v saved
	if err := nbt.UnmarshalEncoding(value, &v, nbt.LittleEndian); err != nil {
		return s, fmt.Errorf("trader: read schedule: %w", err)
	}
	s.next, s.due, s.days, s.out = v.Next, v.Due, v.Days, v.ID
	return s, nil
}

// Save encodes the schedule as BDS saves it.
func (s *Schedule) Save() ([]byte, error) {
	v := saved{Next: s.next, Due: s.due, Days: s.days, ID: s.out}
	b, err := nbt.MarshalEncoding(v, nbt.LittleEndian)
	if err != nil {
		return nil, fmt.Errorf("trader: write schedule: %w", err)
	}
	return b, nil
}

// Tick rolls for a trader when the day of the last roll is over, and reports whether it rolled:
// the schedule changed then. now is the world's game tick, whatever the time of day.
func (s *Schedule) Tick(now int64, rnd Random) (rolled bool) {
	if now < s.next {
		return false
	}
	s.next = now + checkEvery
	if rnd.Float32() < chances[min(max(int(s.days), 0), len(chances)-1)] {
		s.days, s.due = 0, true
	} else {
		s.days++
	}
	return true
}

// Due reports a trader that waits for a place.
func (s *Schedule) Due() bool { return s.due }

// Out is the unique ID of the trader that came last, NoTrader for none.
func (s *Schedule) Out() int64 { return s.out }

// Came notes that the trader due came, with its unique ID.
func (s *Schedule) Came(id int64) { s.due, s.out = false, id }

// Column is a place's block X and Z.
type Column [2]int

// Places draws the columns to try this tick, in order: by the bell near one of the players in the
// overworld, picked at random, then those around that player. players are where their feet are, and
// bell finds the bell of the village one of them is at.
func Places(players []mgl32.Vec3, bell func(at mgl32.Vec3) (Column, bool), rnd Random) (columns []Column) {
	if len(players) == 0 {
		return nil
	}
	at := players[0]
	if len(players) > 1 {
		at = players[rnd.IntN(len(players))]
	}
	if b, ok := bell(at); ok {
		columns = append(columns, atBell(b, rnd))
	}
	return append(columns, inTheWild(at, rnd)...)
}

// atBell draws the column by a bell the trader comes to.
func atBell(bell Column, rnd Random) Column {
	reach := 1 + rnd.IntN(bellReach)
	return around(float64(bell[0]), float64(bell[1]), reach, rnd)
}

// inTheWild draws the columns around a player to try, in order: mostly none, since a trader
// without a bell seldom comes.
func inTheWild(at mgl32.Vec3, rnd Random) []Column {
	if rnd.Float32() >= wildChance {
		return nil
	}
	c := make([]Column, wildTries)
	for i := range c {
		c[i] = around(float64(at[0]), float64(at[2]), wildReach, rnd)
	}
	return c
}

// around draws a column at a distance in any direction. BDS reads a number of degrees as
// radians here, which still reaches every direction.
func around(x, z float64, reach int, rnd Random) Column {
	const circle = 360
	sin, cos := math.Sincos(float64(rnd.Float32() * circle))
	return Column{
		int(math.Floor(x)) + int(math.Floor(cos*float64(reach))),
		int(math.Floor(z)) + int(math.Floor(sin*float64(reach))),
	}
}
