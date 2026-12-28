// Package wolf is what is a wolf's own: the armour it wears, and how it shakes off water, as BDS 1.26.70's
// wolf class. It is marked wet while it
// is in water or rain, and a shake that is running stops there. Once the wet wolf is out of the
// water and rain, on the ground and done with its path, it starts a shake, which the client
// animates; when the shake is over the wolf is dry again.
//
// API: internal (one mob's own numbers; actor/mob is the way to a wolf).
package wolf

import (
	"fmt"
	"slices"

	"github.com/helix-bedrock/helix-data/data"
)

const (
	// step is what the shake timer goes up by each tick, end where the shake is over.
	step = 0.05
	end  = 2
)

// Shake is a wolf's wet and shake state.
type Shake struct {
	// wet is set until a shake dried it, shaking while a shake runs.
	wet, shaking bool
	// timer is how far the shake is.
	timer float32
}

// Tick runs the part of a wolf's tick before it may start a shake. wetNow is whether it is in
// water or rain. stopped reports a shake that ends there, first the first tick of a shake.
func (s *Shake) Tick(wetNow bool) (stopped, first bool) {
	if wetNow {
		s.wet = true
		if s.shaking || s.timer > 0 {
			s.shaking, s.timer = false, 0
			stopped = true
		}
	}
	if s.shaking || s.timer > 0 {
		first = s.timer == 0
		was := s.timer
		s.timer += step
		if was >= end {
			*s = Shake{}
		}
	}
	return stopped, first
}

// Ready reports whether a wet wolf may start a shake, if it stands still on dry ground.
func (s *Shake) Ready() bool { return s.wet && !s.shaking && s.timer == 0 }

// Start starts a shake.
func (s *Shake) Start() { s.shaking, s.timer = true, 0 }

// Armour is an item that, worn, takes hits in place of its wearer: wolf armour.
type Armour struct {
	data.DamageAbsorption
	// causes are the numbers of the damage causes it takes; any other goes past it.
	causes []int
}

// LoadArmour reads the items that take hits for their wearer, by name. causeNamed gives the number of a
// damage cause.
func LoadArmour(causeNamed func(name string) (int, bool)) (map[string]Armour, error) {
	items, err := data.DamageAbsorptionData()
	if err != nil {
		return nil, err
	}
	m := make(map[string]Armour, len(items))
	for name, d := range items {
		a := Armour{DamageAbsorption: d}
		for _, cause := range d.Causes {
			c, ok := causeNamed(cause)
			if !ok {
				return nil, fmt.Errorf("wolf: %s absorbs the unknown damage cause %q", name, cause)
			}
			a.causes = append(a.causes, c)
		}
		m[name] = a
	}
	return m, nil
}

// Takes reports whether the armour takes damage of a cause.
func (a Armour) Takes(cause int) bool { return slices.Contains(a.causes, cause) }

// Cracked reports whether wear from left to now points of durability shows a crack: it passes one of the
// armour's points, or breaks it.
func (a Armour) Cracked(left, now int32) bool {
	return now < 0 || slices.ContainsFunc(a.Cracks, func(at int32) bool { return left > at && at >= now })
}
