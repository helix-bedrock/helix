package item

import "github.com/helix-bedrock/protocol"

// NoShield is the ID of no shield in hand.
const NoShield int32 = -1

// Shield is a player's shield in hand, as BDS keeps it in the player's actor flags, the shield's
// stack and the player's tick, with the arm swing that keeps it down. Runs: the player's region.
type Shield struct {
	// Cooldown is the ticks left before the shield may go up again.
	Cooldown int32
	// Blocked is that it blocked a hit this tick, and Worn that this wore it.
	Blocked, Worn bool
	// clock counts the player's ticks; raisedAt is the first tick that found the shield in
	// raisedID up, 0 while there is none, and seenAt what the last tick found there.
	clock, raisedAt, seenAt int64
	raisedID                int32
	// swing is the ticks of the arm swing so far; swinging while it runs.
	swing    int32
	swinging bool
	// up is that it is held up, and moving that it goes up or down.
	up, moving bool
}

// Blocks reports whether the shield with the ID stops a hit from in front: it is up and no tick
// has found it up yet, or that was at least raise ticks ago. So a shield blocks in the tick it
// goes up, by sneaking or as its cooldown ends, and then not again until it is raised.
func (s *Shield) Blocks(id int32, raise int64) bool {
	return s.up && (s.raisedAt == 0 || s.raisedID != id || s.clock-s.raisedAt >= raise)
}

// Tick counts on the clock, the cooldown and the swing of length swing, and finds the shield with
// the ID in hand (NoShield for none) up or down. Raise follows it.
func (s *Shield) Tick(id, swing int32) {
	s.clock++
	if s.Cooldown > 0 {
		s.Cooldown--
	}
	s.tickSwing(swing)
	s.Blocked, s.Worn = false, false
	switch {
	case !s.up || id == NoShield:
		s.raisedAt, s.raisedID = 0, NoShield
	case s.raisedAt == 0 || s.raisedID != id:
		s.raisedAt, s.raisedID = s.clock, id
	}
	if id != NoShield {
		s.moving = s.raisedAt != s.seenAt
		s.seenAt = s.raisedAt
	}
}

// Raise holds the shield up or down.
func (s *Shield) Raise(up bool) {
	s.moving = s.moving || up && !s.up
	s.up = up
}

// Up reports whether it is held up.
func (s *Shield) Up() bool { return s.up }

// Lower takes the shield down at once and ends the swing; it reports whether that shows.
func (s *Shield) Lower() bool {
	shown := s.Flags() != 0
	*s = Shield{Cooldown: s.Cooldown, clock: s.clock}
	return shown
}

// StartSwing swings the arm, for length ticks: a swing past its first half starts over.
func (s *Shield) StartSwing(length int32) {
	if s.swinging && s.swing >= 0 && s.swing < length/2 {
		return
	}
	s.swing, s.swinging = -1, true
}

// Swinging reports whether the arm swings.
func (s *Shield) Swinging() bool { return s.swinging }

// tickSwing counts the arm swing on.
func (s *Shield) tickSwing(length int32) {
	if !s.swinging {
		return
	}
	s.swing++
	if s.swing >= length {
		s.swing, s.swinging = 0, false
	}
}

// flagsPerSet is how many actor flags one set holds: the shield's are in the second.
const flagsPerSet = 64

// Flags are the actor flags of the shield, in the second set.
func (s *Shield) Flags() int64 {
	var f int64
	for _, b := range [...]struct {
		on   bool
		flag int
	}{
		{s.up, protocol.EntityDataFlagBlocking},
		{s.moving, protocol.EntityDataFlagTransitionBlocking},
		{s.Blocked, protocol.EntityDataFlagBlockedUsingShield},
		{s.Worn, protocol.EntityDataFlagBlockedUsingDamagedShield},
	} {
		if b.on {
			f |= 1 << (b.flag - flagsPerSet)
		}
	}
	return f
}

// What worn armour takes off a hit: what toughness is worth, the shares armour points give, and the
// points from which the most is taken.
const (
	toughnessShare  = 0.25
	toughnessBase   = 2
	armorPerPoint   = 25
	armorMinShare   = 0.2
	armorFullPoints = 20
	// ArmorMaxShare is the most armour takes off a hit.
	ArmorMaxShare = 0.8
)

// ArmorShare is the share of damage that armour of points and toughness takes away, at most most past
// the full points.
func ArmorShare(points, toughness, damage, most float32) float32 {
	if points <= 0 {
		return 0
	}
	// The hit wears the points down before they count.
	x := points - damage/(toughness*toughnessShare+toughnessBase)
	if x > armorFullPoints {
		return most
	}
	return max(x, points*armorMinShare) / armorPerPoint
}
